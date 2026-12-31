import plugin from 'tailwindcss/plugin'

// Colors live in index.css as "r g b" variables, one set per theme. Each also has
// a default alpha (`--name-a`), used unless a class asks for its own (bg-border/60).
const themed = name => ({ opacityValue }) =>
  opacityValue === undefined || String(opacityValue).startsWith('var(')
    ? `rgb(var(--${name}) / var(--${name}-a, 1))`
    : `rgb(var(--${name}) / ${opacityValue})`

/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        // Surfaces are translucent so panels read as frosted glass over the
        // purple-bloom backdrop defined in index.css. surface-0 stays opaque
        // since it's the base canvas (nothing sits behind it to refract).
        canvas: themed('canvas'),
        surface: {
          0: themed('surface-0'),
          1: themed('surface-1'),
          2: themed('surface-2'),
          3: themed('surface-3'),
          4: themed('surface-4'),
        },
        border: themed('border'),
        accent: {
          DEFAULT: themed('accent'),
          dim: themed('accent-dim'),
          bright: themed('accent-bright'),
        },
        text: {
          primary: themed('text-primary'),
          secondary: themed('text-secondary'),
          muted: themed('text-muted'),
        },
        danger: themed('danger'),
        warning: themed('warning'),
        success: themed('success'),
      },
      boxShadow: {
        glow: '0 0 20px -4px rgba(157, 77, 255, 0.55)',
        'glow-sm': '0 0 12px -3px rgba(157, 77, 255, 0.50)',
        'glow-lg': '0 0 36px -6px rgba(157, 77, 255, 0.60)',
      },
      fontFamily: {
        sans: ['"Inter"', '"Segoe UI"', 'system-ui', 'sans-serif'],
        mono: ['"JetBrains Mono"', '"Cascadia Code"', 'monospace'],
      },
    },
  },
  plugins: [
    // `light:` for the few spots the theme variables can't cover.
    plugin(({ addVariant }) => addVariant('light', ':root[data-theme="light"] &')),
  ],
}
