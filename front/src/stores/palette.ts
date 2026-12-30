import { create } from 'zustand'

export const PALETTES = [
  'ocean',
  'indigo',
  'iris',
  'plum',
  'pink',
  'rose',
  'garnet',
  'clay',
  'amber',
  'olive',
  'jade',
  'cyan',
  'slate',
  'graphite',
  'taupe',
  'mocha',
] as const
const KEY = 'x-ui.palette'

function parsePalette(value: string | null) {
  return PALETTES.find((p) => p === value) ?? PALETTES[0]
}

function readPalette() {
  return parsePalette(localStorage.getItem(KEY))
}

export const usePalette = create(readPalette)

export function setPalette(input: string) {
  const value = parsePalette(input)
  localStorage.setItem(KEY, value)
  usePalette.setState(value)
}

function applyPalette(value: (typeof PALETTES)[number]) {
  document.documentElement.dataset.palette = value
}

applyPalette(usePalette.getState())
usePalette.subscribe(applyPalette)
window.addEventListener('storage', (e) => {
  if (e.key === KEY || e.key === null) {
    usePalette.setState(readPalette())
  }
})
