# RuaLens logo

The symbol is the turret eye of a chameleon. A chameleon mimics its surroundings, as spoofed senders mimic real ones;
the eye that sees through it is built like a lens. It is five nested circles, each shifted towards the gaze.

## Files

| File | Use |
|---|---|
| `rualens-symbol.svg` | Symbol in colour |
| `rualens-symbol-black.svg`, `rualens-symbol-white.svg` | Symbol in one colour |
| `rualens-horizontal.svg`, `rualens-horizontal-dark.svg` | Primary lockup, for light and dark backgrounds |
| `rualens-stacked.svg`, `rualens-stacked-dark.svg` | Stacked lockup, for square spaces |
| `rualens-horizontal-black.svg`, `rualens-horizontal-white.svg`, `rualens-stacked-black.svg`, `rualens-stacked-white.svg` | Lockups in one colour |
| `rualens-wordmark.svg` | Name only, where the symbol is already shown |

All files have a transparent background. The app draws the logo from `ui/src/components/Logo.tsx`, which holds the
same paths, and its favicons live in `ui/public`. `ui/public/email-logo.png`, the symbol for emails, is copied to
`core/internal/zitadel/brand/symbol.png`, which `bootstrap` gives Zitadel as its logo and icon.

## Colours

| Name | HEX | RGB | Role |
|---|---|---|---|
| Chameleon teal | `#0F9D8A` | 15 157 138 | Outer rim and inner ring |
| Leaf green | `#7BC86C` | 123 200 108 | Middle band |
| Deep navy | `#1F2A44` | 31 42 68 | Pupil and wordmark |
| White | `#FFFFFF` | 255 255 255 | Eye white |

## Typography

The wordmark is set in Outfit SemiBold (SIL Open Font License) and converted to outlines. Do not retype the name in a
live font.

## Clear space and minimum size

- Keep clear space of a quarter of the symbol's diameter on every side.
- Use the symbol at 16 px or more, and the horizontal lockup at 96 px wide or more. Below that, use the symbol alone.

## Don't

- Recolour the rings, change their order or centre them: the offset is the idea.
- Turn the colour symbol into one colour by recolouring it: the rings merge. Use the black or white files.
- Stretch, rotate, outline, or add shadows or gradients.
- Place the colour symbol on busy photos or on teal or green backgrounds.
