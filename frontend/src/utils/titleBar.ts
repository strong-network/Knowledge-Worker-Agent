// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// With the installed app's title bar hidden (Chrome's window controls
// overlay), the window buttons are drawn on the theme colour, over the page's
// top row: give them the colour of the row under them, in either theme. On the
// right (Windows, Linux), that's the tab strip where it shows. On the left
// (macOS), it's the sidebar's header or rail, left of the tab strip. Otherwise
// it's the headers. With the title bar shown, the page's own theme colours
// apply again.
let apply: () => void = () => {}

// Chrome's window controls overlay, which TypeScript's DOM types don't have yet.
type ControlsOverlay = EventTarget & { visible: boolean; getTitlebarAreaRect(): DOMRect }
const controlsOverlay = (): ControlsOverlay | undefined =>
  (navigator as Navigator & { windowControlsOverlay?: ControlsOverlay }).windowControlsOverlay

/** Whether the window buttons are on the left: the title bar area starts after them. */
function buttonsOnLeft(): boolean {
  const overlay = controlsOverlay()
  return !!overlay?.visible && overlay.getTitlebarAreaRect().x > 0
}

export function matchTitleBarColor(): void {
  if (typeof window === 'undefined' || !window.matchMedia) return
  const hidden = window.matchMedia('(display-mode: window-controls-overlay)')
  const metas = Array.from(document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]'))
  const own = metas.map((m) => m.content)
  apply = () => {
    const strip = document.querySelector<HTMLElement>('.tab-strip')
    const overStrip = !!strip && strip.offsetParent !== null && !buttonsOnLeft()
    const token = overStrip ? '--tabstrip-bg' : '--surface'
    const row = hidden.matches ? getComputedStyle(document.documentElement).getPropertyValue(token).trim() : ''
    metas.forEach((m, i) => { m.content = row || own[i] })
  }
  apply()
  hidden.addEventListener('change', apply)
  controlsOverlay()?.addEventListener('geometrychange', () => apply())
  // The tab strip hides on a narrow window.
  window.matchMedia('(max-width: 768px)').addEventListener('change', () => apply())
  new MutationObserver(() => apply()).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
}

/** Looks again at the top row, when the tab strip comes or goes. */
export function refreshTitleBarColor(): void {
  apply()
}
