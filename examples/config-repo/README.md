# Example configuration repository

A small configuration repository for central configuration, to copy as the
start of your own. It has one artifact of each kind, and a connector for each
way users connect to one.

- To point workspaces at a repository, see
  [Set up central configuration](https://docs.citrix.com/en-us/securspaces/knowledge-worker-agent/administer/set-up-central-configuration.html).
- For the full format, see
  [Configuration repository](https://docs.citrix.com/en-us/securspaces/knowledge-worker-agent/reference/configuration-repository.html).

## What's in it

```text
assignment.jsonc                   registers the artifacts and assigns them to projects
artifacts/
  mcp/
    microsoft-learn.json           a connector that needs no account
    atlassian.json                 a connector users sign in to in the browser
    acme-docs.json                 a connector that takes each user's own API key
  provider/onprem.json             a model provider on a private endpoint
  provider/gateway.json            a model provider users sign in to
  agents/writer.md                 an agent
  context/style.md                 guidance added to every chat
  skills/meeting-notes/SKILL.md    a skill
  vocabulary/org.md                names for dictation
```

Acme is a fictional company. Microsoft Learn and Atlassian are real services.
The Acme Docs connector and the model provider point at `example.com`
addresses, so they work only once you point them at real servers.

## Try it

1. Copy this folder to the workspace, or push it to a Git repository the
   workspace can read.
2. Set these environment variables for Knowledge Worker Agent, then restart it:

   | Variable | Value |
   | --- | --- |
   | `KWA_CONFIG_REPO_URL` | The folder's path, or the repository's Git URL |
   | `KWA_PROJECT_ID` | `proj_team` |
   | `KWA_CENTRAL_CONFIG` | `true` |

   If the configuration is a folder of a larger repository, also set
   `KWA_CONFIG_REPO_SUBDIR` to that folder's path in the repository, such as
   `config`. Only that folder is checked out.

3. Check the log. At startup it shows the project and what it wrote:

   ```text
   ✓ Central configuration: project proj_team → … (mcp=3 agents=1 context=1 skills=1 provider=0 vocabulary=1)
   ```

4. Open the connectors. The three connectors are marked **Provided by IT**, and
   they're switched off.

Don't use `proj_onprem` until its provider points at a real endpoint. With
`KWA_CENTRAL_CONFIG` on, assigned providers replace the built-in ones, so the
workspace would have no model that works.

## How it fits together

**`assignment.jsonc`** is the one control file. It registers each artifact
under an ID, with its path, and assigns IDs to projects. A project gets exactly
the IDs it lists; to share an artifact, list its ID in each project. An ID
stands for one version of an artifact, so to change one, add it under a new ID.
Vocabularies are the exception, and you can edit them in place.

**Connectors** are opencode configuration fragments with an `mcp` block, plus
a `kwa` block that tells users how to connect (`sds`, its old name, still works):

| File | `kwa.auth.type` | Users see |
| --- | --- | --- |
| `microsoft-learn.json` | `none` | Nothing to do. It works once it's on. |
| `atlassian.json` | `oauth` | **Sign in**, to sign in in the browser. |
| `acme-docs.json` | `api-key` | **Add key**, to add their own key. `header` and `scheme` send it as `X-API-Key: <key>`. |

A connector protected by Microsoft Entra ID, such as Microsoft Work IQ, uses
`entra`: Knowledge Worker Agent signs users in itself, with the app registration
in `KWA_ENTRA_CLIENT_ID` and `KWA_ENTRA_TENANT_ID`. Its artifact can name its own
app instead, with `clientId` and `tenant` beside `type`:

```jsonc
"kwa": { "auth": { "type": "entra", "label": "Work IQ",
                   "clientId": "<application (client) ID>", "tenant": "<directory (tenant) ID>" } }
```

The sign-in asks Microsoft for the permission the connector publishes. Some
connectors publish it by an address that Microsoft can't find in your tenant,
and the sign-in fails with AADSTS500011. Name the permission yourself with
opencode's `oauth.scope` in the connector's entry, by the application ID of the
API the permission belongs to:

```jsonc
"oauth": { "scope": "<API application ID>/.default" }
```

Connectors that name the same app and tenant share one sign-in, and the
connectors list shows them as one entry, Microsoft 365: one switch turns them
all on, users sign in once, and each connector turned on later joins the
sign-in.

A connector Knowledge Worker Agent signs in to has an **Access** setting in
**Connectors**: **Read-only**, **Read and write**, or a choice of tools. Its
`access` block, beside `auth`, says which of the server's tools only read and
which make changes, by the names the server lists. A tool it doesn't name counts
as one that makes changes, unless the server marks it read-only. Users start on
`default`, `read` unless you say `write`; `max: "read"` keeps them there.
`changes` fills in "The agent will be able to … as you" in the confirmation
users see before they allow changes:

```jsonc
"access": { "default": "read", "changes": "send, reply to and delete email",
            "reads": ["ListMessages", "GetMessage"], "writes": ["SendMail", "DeleteMessage"] }
```

An artifact never sets `enabled`. Assigned connectors start switched off, and
each user turns on the ones they want.

`kwa.description`, in connectors and the model provider, says in one sentence
what the item gives users. Knowledge Worker Agent shows it when it tells users
about a connector or model provider they haven't set up.

**The model provider** defines a private endpoint and its models, with a cost
and a limit for each. Its `kwa` block says who provides the key (`managed`: you
do) and which models back **Default** and **Thinking**.

**The gateway provider** reaches Anthropic's models through an AI gateway that
each user signs in to with OpenID Connect (`oidc`). It uses opencode 2.x's
`providers` schema. Users sign in in **Accounts & connections**: they open the
sign-in page, then paste the address their browser lands on. Knowledge Worker
Agent keeps the sign-in renewed and stores it in the workspace only; opencode
never sees the token. The identity provider must offer the authorization code
flow with PKCE to a public client, and refresh tokens for `offline_access`.

**The agent, context and skill** use opencode's own formats: an agent file, a
Markdown file added to every chat's instructions, and a folder with a
`SKILL.md`.

**The vocabulary** is a Markdown table that teaches dictation Acme's names.

**Never put a secret in the repository.** The provider reads its key from the
`ACME_MODELS_KEY` environment variable, with opencode's `{env:…}` substitution.
`{file:…}` reads a file instead, but opencode rejects its whole configuration
while that file is missing, which stops every chat. Each user's API key stays
in their own workspace.

Not shown here, and described in the reference: `deny`, `mcp_default_on`,
connectors of type `setup` and `local`, and providers that opencode already
knows.
