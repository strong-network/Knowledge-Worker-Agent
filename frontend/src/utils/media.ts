// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Video and audio files the file panel and replies play in place, from the
// raw file route. Whether the browser can decode one shows only when it tries:
// a player that fails offers the download instead.
export type MediaKind = 'video' | 'audio'

const KINDS: Record<string, MediaKind> = {
  mp4: 'video', m4v: 'video', webm: 'video', mov: 'video', ogv: 'video', mkv: 'video', avi: 'video', wmv: 'video',
  mp3: 'audio', wav: 'audio', m4a: 'audio', aac: 'audio', ogg: 'audio', oga: 'audio',
  opus: 'audio', flac: 'audio', weba: 'audio',
}

export function mediaKind(name: string): MediaKind | null {
  const base = name.replace(/[?#].*$/, '')
  const dot = base.lastIndexOf('.')
  return dot < 0 ? null : KINDS[base.slice(dot + 1).toLowerCase()] ?? null
}
