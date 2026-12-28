# Try it out in Docker behind Tailscale Funnel, with any OpenAI-compatible endpoint

> This setup is for trying Knowledge Worker Agent out in your own environment, not for production.
> It's built for one user in an isolated Citrix SecurSpaces workspace, which is where to run it for
> real work. Read [Security notes](#7-security-notes) before you expose it: whoever holds the access
> token can run commands in the container.

This guide explains how to run [Knowledge Worker Agent](https://github.com/strong-network/Knowledge-Worker-Agent) (KWA) as two long-running containers plus a one-shot key seeder:

- **`kwa`** — the KWA server, Vue UI, and opencode runtime.
- **`tailscale`** — a Tailscale node and Funnel that runs entirely in a container, with no Tailscale Funnel on the host.
- **`kwa-key-seed`** — a short-lived container that waits for KWA to become healthy and stores the model endpoint's API key in KWA's credential store.

The model provider can be **any service that implements an OpenAI-compatible API** (chat completions with streaming and tool calls). The guide uses placeholder names (`myprovider`, `model-a`, `model-b`, `MODEL_API_BASE_URL`, `MODEL_API_KEY`) and placeholder environment-variable names. Substitute your own consistently across `.env`, `docker-compose.yml`, and `config-repo/*`.

---

## 1. Architecture

```
 Browser
    │  HTTPS (public internet)
    ▼
 kwa-tailscale container   (Tailscale node "<hostname>.<tailnet>.ts.net")
    │  Funnel :443  ──►  reverse proxy http://kwa:8765 (compose network)
    ▼
 kwa container             (ghcr.io/strong-network/knowledge-worker-agent:2.4.6)
    ├── KWA server + Vue UI on 0.0.0.0:8765
    │     ├── KWA_API_TOKEN: sign-in screen + Bearer auth on /api/*
    │     ├── Host allowlist: KWA_ALLOWED_HOSTS = <public FQDN>
    │     └── Model provider declared by local central config, auth "user-key"
    │           └── API key read from KWA's credential store (opencode DB, volume)
    │                 └── OpenAI-compatible endpoint {env:MODEL_API_BASE_URL}
    ├── central config repo mounted read-only at /opt/kwa-config
    └── opencode v2.x + chats + DB + credentials in volume kwa-data

 kwa-key-seed (one-shot container)
    └── after kwa is healthy, POSTs MODEL_API_KEY to
        /api/providers/<provider>/key  (same API as Accounts & connections)
```

Two different keys are involved:

| Key | Purpose | Where it lives |
| --- | --- | --- |
| `KWA_API_TOKEN` | KWA app/API access key: login for the browser UI, `Authorization: Bearer …` for scripts | `kwa` and `kwa-key-seed` container environments |
| `MODEL_API_KEY` (whatever you name it) | API key for the OpenAI-compatible endpoint | Stored in KWA's credential store via `POST /api/providers/<provider>/key`; visible in **Accounts & connections**. It is **not** passed to the `kwa` app container. |

Why each piece exists:

- **Docker Compose** runs `kwa`, `tailscale`, and the one-shot `kwa-key-seed`.
- **Tailscale in a container** joins the tailnet as a new machine (`KWA_TAILSCALE_HOSTNAME`), gets a MagicDNS name and TLS certificate, and serves Funnel on `:443` inside its own network namespace. Because `:443` is in the container, it does not conflict with anything on the host, and no Tailscale Funnel or Serve config is needed on the host node.
- **Central configuration** (`KWA_CENTRAL_CONFIG=true`) tells KWA about a non-built-in model provider, its models, and the presets for Default/Thinking/small background jobs. Without it, KWA only surfaces its built-in providers.
- **Provider key in the credential store** (`kwa.auth.type: "user-key"`): KWA checks opencode's credential DB for the provider key, and the UI exposes **Add key / Replace key** under Accounts & connections. `kwa-key-seed` seeds the key through KWA's API so a fresh deployment works unattended.
- **`KWA_API_TOKEN`** gates the public app because KWA's API has no users or permissions of its own and Funnel is reachable from the internet.

---

## 2. Files

Create these files in a new directory. Their contents are in the steps below.

```text
docker-compose.yml                        kwa + kwa-key-seed + tailscale services
.env                                      settings and secrets
.gitignore                                ignores .env, if the directory is a Git repository
config-repo/
  assignment.jsonc                        registers + assigns the provider artifact
  artifacts/provider/<provider>.json      provider + models + KWA auth/presets
tailscale/
  serve.json                              Tailscale Serve/Funnel config
```

`.env` contains secrets, should be `chmod 600`, and must not be committed.

---

## 3. Prerequisites

- Docker Engine and Docker Compose v2, on an x86-64 host: the image is `linux/amd64` only.
- Outbound internet access from the containers, to Tailscale and to the npm registry: KWA downloads opencode on its first start.
- Linux host with `/dev/net/tun` (standard). The Tailscale container gets `NET_ADMIN` and `SYS_MODULE` capabilities and `/dev/net/tun`.
- An **OpenAI-compatible endpoint** reachable from the compose network:
  - Base URL including the API prefix, usually `/v1` (e.g. `https://llm.example.com/v1`). Chat requests go to `<baseURL>/chat/completions`.
  - At least one chat model ID your key is allowed to call.
  - Streaming and tool-calling support recommended for agentic use.
  - Test reachability from a container:
    ```bash
    docker run --rm curlimages/curl:latest -sS -o /dev/null -w '%{http_code}\n' \
      https://llm.example.com/v1/models
    # Any HTTP response means the network path works; 401 is normal without a key.
    ```
- A **Tailscale auth key** for the container machine: create one at <https://console.tailscale.com/admin/settings/keys>. A reusable or one-off key works. Avoid an ephemeral one: Tailscale removes the node soon after it goes offline. Only needed on first join; node state persists in `tailscale-state`.
- **MagicDNS** and **HTTPS certificates** enabled for your tailnet, on the DNS page of the Tailscale admin console.
- The `funnel` [node attribute](https://tailscale.com/kb/1223/funnel#funnel-node-attribute) for the new node, in your tailnet policy file. **Add Funnel to policy** on the Access controls page grants it to `autogroup:member`, which doesn't cover tagged nodes: if your auth key has a tag, add that tag to the attribute's `target`.
- The new node's full MagicDNS name: `<KWA_TAILSCALE_HOSTNAME>.<tailnet>.ts.net`. The hostname must not be in use in your tailnet, or Tailscale adds a suffix such as `-1` and the name no longer matches.

---

## 4. Step-by-step setup

### 4.1 Declare your provider in the central config repo

`config-repo/assignment.jsonc`:

```jsonc
{
  "schema_version": 2,
  "artifacts": {
    "provider": {
      "provider.myprovider.v1": { "path": "artifacts/provider/myprovider.json" }
    }
  },
  "assignments": {
    "projects": {
      "proj_models": {
        "provider": ["provider.myprovider.v1"]
      }
    }
  }
}
```

`config-repo/artifacts/provider/myprovider.json`:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "providers": {
    "myprovider": {
      "name": "My model gateway",
      // Required for a custom provider id in opencode 2.x: the runtime package
      // that speaks the OpenAI-compatible protocol.
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": {
        // No apiKey here: the key comes from KWA's credential store.
        "baseURL": "{env:MODEL_API_BASE_URL}"
      },
      // A custom provider id offers exactly the models listed here.
      "models": {
        "model-a": {
          "name": "Model A",
          "limit": { "context": 131072, "output": 16384 },
          "capabilities": {
            "tools": true,
            "input": ["text"],
            "output": ["text"]
          }
        },
        "model-b": {
          "name": "Model B",
          "limit": { "context": 131072, "output": 16384 },
          "capabilities": {
            "tools": true,
            "input": ["text"],
            "output": ["text"]
          }
        }
      }
    }
  },
  "kwa": {
    "description": "Models served by our OpenAI-compatible endpoint.",
    "auth": {
      // "user-key": the key is stored in KWA's credential store and managed
      // from Accounts & connections. kwa-key-seed adds it from .env.
      "type": "user-key",
      "label": "My model gateway",
      "help": "Add the API key for the model endpoint."
    },
    "presets": {
      "default": "myprovider/model-a",
      "thinking": "myprovider/model-b",
      "small": "myprovider/model-a"
    }
  }
}
```

Notes:

- **Pick a custom provider id** that does not collide with opencode's built-in provider ids (e.g. `myprovider`, `company-gw`, `compat`). A custom id lists exactly the models you declare. If the id matches a built-in provider that auto-discovers models from the endpoint, opencode will add everything the endpoint advertises; see the reachability-probe note in Troubleshooting.
- **`package`** must be `"@opencode/ai/providers/openai-compatible"` for a custom OpenAI-compatible provider in this opencode version. Without it a request fails with `Unsupported package for <provider>/<model>`.
- **Model keys** under `models` become the model IDs visible as `<provider>/<key>`. To send a different upstream ID, add `"modelID": "<upstream-id>"` to the model entry.
- **`limit` and `capabilities`** should reflect your endpoint's real model. `capabilities.tools: true` enables tool calling; `input`/`output` list accepted media (use `["text"]` for text-only models).
- **`kwa.presets`** chooses which model backs Default, Thinking, and small background jobs (such as chat titles). Every nominated model must be listed under `models`.
- **No secrets in the repo.** The URL is substituted at runtime from `MODEL_API_BASE_URL`; the key is stored in KWA's credential store.

### 4.2 Docker Compose: app, key seeder, and Tailscale sidecar

`docker-compose.yml`:

```yaml
services:
  kwa:
    image: ghcr.io/strong-network/knowledge-worker-agent:2.4.6
    container_name: kwa
    restart: unless-stopped
    ports:
      # Loopback-only, for local checks and scripts.
      # Public access is exclusively through the tailscale service.
      - "127.0.0.1:${KWA_LOCAL_PORT:-8765}:8765"
    environment:
      HOME: /home/developer
      KWA_HOST: 0.0.0.0
      KWA_PORT: "8765"
      KWA_PENDO: "off"
      KWA_API_TOKEN: ${KWA_API_TOKEN:?set KWA_API_TOKEN in .env}
      KWA_ALLOWED_HOSTS: ${KWA_PUBLIC_HOST:?set KWA_PUBLIC_HOST in .env}
      KWA_CENTRAL_CONFIG: "true"
      KWA_CONFIG_REPO_URL: /opt/kwa-config
      KWA_PROJECT_ID: ${KWA_PROJECT_ID:-proj_models}
      # Endpoint URL only; the provider key is in KWA's credential store.
      MODEL_API_BASE_URL: ${MODEL_API_BASE_URL:?set MODEL_API_BASE_URL in .env}
      KWA_OBSIDIAN_AUTO_INSTALL: "off"
    volumes:
      - kwa-data:/home/developer
      - ./config-repo:/opt/kwa-config:ro
    healthcheck:
      test: ["CMD", "/usr/bin/knowledge-worker-agent", "health"]
      interval: 10s
      timeout: 15s
      # The first start downloads opencode, which can take a while.
      start_period: 180s
      retries: 5

  kwa-key-seed:
    image: curlimages/curl:latest
    container_name: kwa-key-seed
    restart: "no"
    depends_on:
      kwa:
        condition: service_healthy
    environment:
      KWA_API_TOKEN: ${KWA_API_TOKEN:?set KWA_API_TOKEN in .env}
      KWA_PUBLIC_HOST: ${KWA_PUBLIC_HOST:?set KWA_PUBLIC_HOST in .env}
      MODEL_API_KEY: ${MODEL_API_KEY:?set MODEL_API_KEY in .env}
      KWA_PROVIDER_ID: ${KWA_PROVIDER_ID:-myprovider}
    entrypoint: ["/bin/sh", "-c"]
    command:
      - |
        set -eu
        # Use the allowlisted public Host: KWA refuses an unknown Host header.
        curl -fsS -m 30 -X POST \
          -H "Host: $$KWA_PUBLIC_HOST" \
          -H "Authorization: Bearer $$KWA_API_TOKEN" \
          -H "Content-Type: application/json" \
          --data "{\"key\":\"$$MODEL_API_KEY\"}" \
          "http://kwa:8765/api/providers/$$KWA_PROVIDER_ID/key"
        echo " -> model provider key stored in KWA credential store"

  tailscale:
    image: tailscale/tailscale:stable
    container_name: kwa-tailscale
    hostname: ${KWA_TAILSCALE_HOSTNAME:-kwa-funnel}
    restart: unless-stopped
    environment:
      TS_AUTHKEY: ${TS_AUTHKEY:?set TS_AUTHKEY in .env}
      TS_STATE_DIR: /var/lib/tailscale
      TS_USERSPACE: "false"
      TS_AUTH_ONCE: "true"
      TS_ENABLE_HEALTH_CHECK: "true"
      TS_SERVE_CONFIG: /config/serve.json
    volumes:
      - tailscale-state:/var/lib/tailscale
      # Mount the directory (not the single file) so Tailscale watches for edits.
      - ./tailscale:/config:ro
    devices:
      - /dev/net/tun:/dev/net/tun
    cap_add:
      - NET_ADMIN
      - SYS_MODULE
    depends_on:
      kwa:
        condition: service_started

volumes:
  kwa-data:
  tailscale-state:
```

Why these settings matter:

| Setting | Why |
| --- | --- |
| `kwa` `HOME: /home/developer` | The image runs as root with WORKDIR `/home/developer`, but Docker defaults `HOME=/root`. Pointing `HOME` at the mounted volume puts KWA's home, opencode binary/config/skills, DB, chats and credential store in `kwa-data`. |
| `kwa` `KWA_HOST: 0.0.0.0` | KWA defaults to listening on loopback only; inside Docker it must listen on the bridge interface for the sidecar's proxy to reach it. Host exposure is still restricted by the loopback-only port mapping. |
| `kwa` `KWA_API_TOKEN` | Public app/API access key: sign-in screen, session cookie, or Bearer auth. Required because Funnel is public. |
| `kwa` `KWA_ALLOWED_HOSTS` | KWA rejects unknown `Host` headers. Must be the sidecar's public MagicDNS name. `kwa` (the compose service name) is intentionally not allowlisted. |
| `kwa` `KWA_CENTRAL_CONFIG`, `KWA_CONFIG_REPO_URL`, `KWA_PROJECT_ID` | Enable central configuration and select the project in `assignment.jsonc`. |
| `kwa` `MODEL_API_BASE_URL` only | The endpoint URL is passed to the app container; `MODEL_API_KEY` is not. |
| `kwa-key-seed` | One-shot (`restart: "no"`), waits for `kwa` healthy, then POSTs the key to `/api/providers/<provider>/key`. It sends `Host: $KWA_PUBLIC_HOST` because KWA rejects `Host: kwa:8765`. Each run replaces the stored key with the `.env` value (idempotent). |
| `tailscale` `hostname` | The new tailnet machine's name; its FQDN is `<hostname>.<tailnet>.ts.net` and must equal `KWA_PUBLIC_HOST`. |
| `tailscale` `TS_AUTHKEY` | Joins the tailnet on first start. Persisted node state lives in `tailscale-state`. |
| `tailscale` `TS_USERSPACE: "false"` + TUN + caps | Uses kernel networking through the TUN device, inside the container's own network namespace. |
| `tailscale` `TS_SERVE_CONFIG=/config/serve.json` | Applies Funnel/Serve config at boot and on edits. |

### 4.3 Funnel config for the sidecar

`tailscale/serve.json`:

```json
{
  "TCP": {
    "443": {
      "HTTPS": true
    }
  },
  "Web": {
    "${TS_CERT_DOMAIN}:443": {
      "Handlers": {
        "/": {
          "Proxy": "http://kwa:8765"
        }
      }
    }
  },
  "AllowFunnel": {
    "${TS_CERT_DOMAIN}:443": true
  }
}
```

`${TS_CERT_DOMAIN}` is replaced by the Tailscale container at runtime with the node's full MagicDNS name, so the file does not hard-code the tailnet. `Proxy` points at the `kwa` service on the compose network. Set `AllowFunnel` to `true` to expose publicly; `false` keeps it tailnet-only.

### 4.4 `.env`

```bash
touch .env && chmod 600 .env
openssl rand -hex 32   # for KWA_API_TOKEN
```

Contents:

```dotenv
KWA_TAILSCALE_HOSTNAME=kwa-funnel
KWA_PUBLIC_HOST=kwa-funnel.your-tailnet.ts.net
TS_AUTHKEY=tskey-auth-...
KWA_API_TOKEN=<long random hex token>
MODEL_API_BASE_URL=https://llm.example.com/v1
MODEL_API_KEY=sk-...
KWA_PROJECT_ID=proj_models
KWA_PROVIDER_ID=myprovider
KWA_LOCAL_PORT=8765
```

Keep `KWA_TAILSCALE_HOSTNAME` and the prefix of `KWA_PUBLIC_HOST` identical. `MODEL_API_BASE_URL` should include `/v1` (or whatever prefix your endpoint expects before `/chat/completions`).

### 4.5 Start and verify locally

```bash
docker compose up -d
docker compose ps -a
docker compose logs -f --tail 50
```

Expected:

- `kwa` becomes `healthy`.
- `kwa-key-seed` exits `0` and logs `{"ok":true}` plus `-> model provider key stored in KWA credential store`.
- `kwa` logs show central configuration materialized for your project, your models discovered, and `OpenCode model refresh: 1/1 provider(s) usable`.
- `kwa-tailscale` joins the tailnet, gets a certificate for the MagicDNS name, logs `listening on …:443` and `Startup complete`.

Manual checks:

```bash
set -a; . ./.env; set +a

curl -sS http://127.0.0.1:$KWA_LOCAL_PORT/api/status
# {"opencode_ready":true,"status":"ready"}

curl -sS -H "Authorization: Bearer $KWA_API_TOKEN" http://127.0.0.1:$KWA_LOCAL_PORT/api/models
# ["myprovider/model-a","myprovider/model-b"]

curl -sS -H "Authorization: Bearer $KWA_API_TOKEN" http://127.0.0.1:$KWA_LOCAL_PORT/api/providers
# provider id has "authType":"user-key", "authenticated":true, "reachability":"ok"

curl -sS -N -H "Authorization: Bearer $KWA_API_TOKEN" -H 'Content-Type: application/json' \
  -d '{"prompt":"Reply with exactly the word OK and nothing else."}' \
  http://127.0.0.1:$KWA_LOCAL_PORT/api/chat
```

To add or replace the provider key by hand, make the same call as the UI button:

```bash
curl -sS -X POST -H "Authorization: Bearer $KWA_API_TOKEN" -H 'Content-Type: application/json' \
  --data "{\"key\":\"$MODEL_API_KEY\"}" \
  "http://127.0.0.1:$KWA_LOCAL_PORT/api/providers/$KWA_PROVIDER_ID/key"
```

or in the browser: **Accounts & connections → your provider → Add key / Replace key**.

### 4.6 Verify the public Funnel URL

Funnel runs inside `kwa-tailscale`; nothing needs to run on the host. Check it with:

```bash
docker compose exec tailscale tailscale funnel status
```

Expected:

```text
# Funnel on:
#     - https://kwa-funnel.your-tailnet.ts.net

https://kwa-funnel.your-tailnet.ts.net (Funnel on)
|-- / proxy http://kwa:8765
```

Public checks, in the same shell. The public DNS name can take up to 10 minutes to appear:

```bash
URL="https://${KWA_PUBLIC_HOST}"
curl -sS "$URL/api/status"                                   # ready
curl -sS -o /dev/null -w '%{http_code}\n' "$URL/"           # 200
curl -sS -o /dev/null -w '%{http_code}\n' "$URL/api/models" # 401 without token
curl -sS -H "Authorization: Bearer $KWA_API_TOKEN" "$URL/api/models"
curl -sS -N -H "Authorization: Bearer $KWA_API_TOKEN" -H 'Content-Type: application/json' \
  -d '{"prompt":"Reply with exactly the word OK and nothing else."}' \
  "$URL/api/chat"
```

Open `https://<KWA_PUBLIC_HOST>/` in a browser and sign in with `KWA_API_TOKEN`.

---

## 5. Adapting to a different OpenAI-compatible endpoint

1. **Endpoint** — set `MODEL_API_BASE_URL` in `.env` to your base URL, usually ending in `/v1`. Verify network reachability from a container on the compose network.
2. **Provider id** — choose a custom id (e.g. `myprovider`) and use it consistently in:
   - `config-repo/artifacts/provider/<id>.json` (object key under `providers`, `kwa.presets` prefixes),
   - `config-repo/assignment.jsonc` (artifact id/path, project),
   - `.env` (`KWA_PROVIDER_ID`, `KWA_PROJECT_ID`),
   - `docker-compose.yml` defaults.

   The provider id must contain only characters valid in an opencode model reference.
3. **Model IDs** — list exactly the models you want under `providers.<id>.models`. The key is the model ID after the provider prefix. Use `"modelID"` if the upstream ID differs from the config key. Set realistic `limit` and `capabilities` (`tools`, `input`, `output`).
4. **Presets** — point `default`, `thinking`, and `small` at declared models: `<id>/<model-key>`.
5. **Key** — put the endpoint API key in `MODEL_API_KEY` (or your chosen variable) in `.env`. It is seeded into KWA's credential store; never commit it or bake it into the provider file.
6. **Auth type** — `user-key` for a key stored in KWA's credential store (as shown). `managed` with `secretRef` is an alternative where the admin supplies the key through the container environment and KWA only checks that the variable is non-empty.
7. **Restart** — `docker compose up -d` applies changes to `.env` and `docker-compose.yml`, and runs the seeder again. It doesn't notice edits in `config-repo/`: run `docker compose restart kwa` for those.

---

## 6. Operations

### Logs and health

```bash
docker compose logs -f kwa
docker compose logs -f tailscale
docker compose ps -a
docker exec kwa /usr/bin/knowledge-worker-agent health
```

### Restart / apply changes

```bash
docker compose restart kwa                    # after editing config-repo/*
docker compose up -d --force-recreate         # after editing .env or docker-compose.yml
docker compose up -d kwa-key-seed             # re-seed/rotate the provider key only
```

`tailscale/serve.json` is watched inside the sidecar (the directory is mounted); confirm with `docker compose exec tailscale tailscale funnel status`.

### Rotate keys

- `KWA_API_TOKEN`: update `.env`, then `docker compose up -d --force-recreate`. Existing browser cookies become invalid; Bearer clients need the new token.
- `MODEL_API_KEY`: update `.env`, then `docker compose up -d kwa-key-seed`. Check `reachability` in `/api/providers`.
- Tailscale: to recreate the node, follow [Reset](#reset) for `tailscale-state`. Revoke keys/machines in the Tailscale admin console when decommissioning.

### Upgrade images

Pin release tags. Change the tag in `docker-compose.yml`, then:

```bash
docker compose pull
docker compose up -d
```

`kwa-data` (chats, DB, credentials, opencode) and `tailscale-state` (node identity, certs) persist. KWA replaces opencode with the version it's pinned to when it starts.

### Backup

Stop the containers first, so the databases are copied in a consistent state:

```bash
docker compose stop
docker run --rm -v <project>_kwa-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/kwa-data.tgz -C /data .
docker run --rm -v <project>_tailscale-state:/data -v "$PWD":/backup alpine \
  tar czf /backup/tailscale-state.tgz -C /data .
docker compose up -d
```

Both archives contain credentials. Store them as you would `.env`, and don't commit them.

### Reset

Each of these deletes data for good. Run `docker compose down` first, then only the one you need, then `docker compose up -d`.

```bash
# Everything in KWA: chats, files, database, stored credentials, opencode
docker volume rm <project>_kwa-data
```

```bash
# The Tailscale node's identity
docker volume rm <project>_tailscale-state
```

Before you start again with a new Tailscale identity, delete the old machine in the Tailscale admin console, or the new one is named `<hostname>-1` and no longer matches `KWA_PUBLIC_HOST`. `TS_AUTHKEY` must still be valid: a one-off key needs replacing.

`<project>` is the Compose project name (usually the directory name); check `docker volume ls`.

---

## 7. Security notes

- **Funnel is public.** Anyone on the internet can reach the URL. `KWA_API_TOKEN` is the only gate; use a long random value and rotate if leaked. If only your own devices need access, set `AllowFunnel` to `false` to keep it inside your tailnet.
- **KWA's agent acts without asking by default** (`--auto`). A token holder can read/write files in the workspace volume and run tools. Treat the token like shell access to the container.
- **Secret separation**: `KWA_API_TOKEN` and the provider key are in `.env` (chmod 600, gitignored). The `kwa` app container receives `KWA_API_TOKEN` and the endpoint URL but **not** the provider key; the key is stored in opencode's DB in `kwa-data`. The agent runs as root in that container, so it can still read the key there: use a key with a spending limit that you can revoke. The one-shot seeder receives both secrets briefly. Backups of `kwa-data` therefore contain the credential store.
- **`TS_AUTHKEY`** is passed only to the Tailscale container and can register machines in your tailnet. Prefer a tagged key scoped to this use, with the `funnel` attribute granted to the tag, and revoke it when done. Node state (node key) is in `tailscale-state`.
- **Tailscale container capabilities**: `NET_ADMIN`, `SYS_MODULE`, and `/dev/net/tun` are for kernel networking and TUN creation. They are confined to the `kwa-tailscale` container.
- **Host allowlist**: KWA only accepts the public Funnel hostname (plus loopback for local scripts). The seeder sends the public Host header instead of allowing `kwa`.
- **TLS**: HTTPS is terminated by Tailscale Funnel. Plain HTTP between KWA and an internal endpoint is only as private as that network; use HTTPS for the endpoint if it crosses untrusted networks.
- **Only the main port is published**: chat sharing, shared files, and scripts in file previews use other ports, so they don't work through this URL.
- **Analytics off**: `KWA_PENDO=off` disables Citrix Pendo usage analytics.

---

## 8. Troubleshooting

| Symptom | Likely cause / fix |
| --- | --- |
| Error/note `Unsupported package for <provider>/<model>` | A custom provider id needs `"package": "@opencode/ai/providers/openai-compatible"` in the provider artifact. Add it and restart `kwa`. |
| Provider `authenticated: false`, `reason: "no-key"` | No key in KWA's credential store yet. Run `docker compose up -d` to run the seeder again; check `docker compose logs kwa-key-seed`. |
| Seeder logs `curl: (22) ... 403`, KWA logs `Refused request with untrusted Host "kwa:8765"` | KWA's Host allowlist rejects the compose service name. Send `-H "Host: $KWA_PUBLIC_HOST"` (the compose file already does) and make sure `KWA_PUBLIC_HOST` matches `KWA_ALLOWED_HOSTS`. |
| Provider reachability `unreachable`, note about a model being blocked/not found | The provider id auto-discovers extra models from the endpoint, and KWA's reachability probe picked one your key cannot call. Use a custom provider id, or disable every unwanted discovered model with `"disabled": true` in the provider artifact; then restart `kwa`. |
| `/api/models` is empty or missing a model | Model key/preset mismatch, or model disabled. Check `docker compose logs kwa` for the model refresh output; compare with `providers.<id>.models` and `kwa.presets`. |
| Chat fails with an endpoint/404 error | `MODEL_API_BASE_URL` is wrong (missing `/v1`, extra path, or HTTP vs HTTPS). opencode appends `/chat/completions` to `baseURL`. |
| Chat fails with tool/permission errors | Endpoint or model does not support OpenAI-style tool calling. Set `capabilities.tools` truthfully or pick a model that supports tools. |
| Tailscale container restarts / auth-key errors | `TS_AUTHKEY` missing, invalid, expired, or consumed (one-off key). Create a new key, update `.env`, recreate the service. |
| Funnel does not activate; `AllowFunnel` rejected | Funnel is not permitted for the tailnet/node. Add the `funnel` node attribute for the sidecar machine, or for its tag if it has one, and check that HTTPS certificates are enabled. |
| `tls-cert-pending` in Tailscale logs | Normal first-join ACME certificate issuance; wait ~30–60s and check the Funnel status again. |
| Public URL returns 403 `Untrusted Host header` | `KWA_PUBLIC_HOST` does not match the node's MagicDNS FQDN. `KWA_TAILSCALE_HOSTNAME` + tailnet suffix must equal `KWA_PUBLIC_HOST`. If the machine is named `<hostname>-1`, another machine has the name: delete or rename it. |
| Public URL doesn't resolve | Public DNS can take up to 10 minutes after the node first joins. |
| `kwa` becomes `unhealthy` on first start, and the seeder doesn't run | opencode is still downloading, or can't be. Check `docker compose logs kwa`, then run `docker compose up -d` again. |
| Public URL returns 502 while local works | Sidecar cannot reach `kwa:8765`. Both services must share the compose network; check `docker compose ps` and `docker compose logs tailscale`. |
| `docker compose` complains about missing `TS_AUTHKEY`, `KWA_API_TOKEN`, or `MODEL_API_KEY` | `.env` is missing/incomplete; see [`.env`](#44-env). |

Useful inspection commands:

```bash
docker compose exec kwa sh -c 'cat /home/developer/Knowledge_Worker_Agent/.system/config/opencode.json'
docker compose exec kwa sh -c 'cat /home/developer/Knowledge_Worker_Agent/.system/config/opencode.kwa-v2.json'
docker compose exec tailscale tailscale status
docker compose exec tailscale tailscale funnel status
```

To list what opencode actually sees inside the container:

```bash
docker compose exec kwa sh -c 'HOME=/home/developer \
  OPENCODE_CONFIG=/home/developer/Knowledge_Worker_Agent/.system/config/opencode.kwa-v2.json \
  /home/developer/.opencode/bin/v2/opencode models'
```
