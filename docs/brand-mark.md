# DuckOS identity

## Web interface

The web mark is the **Прищур** outline duck. The header, sign-in screen and
startup screen use `BrandMark` in `web/src/icons.tsx`. Its two paths inherit
the current text colour. The tab icon in `web/public/favicon.svg` uses the
same geometry with a light and dark palette. The favicon test compares both
paths. Keep the 32 × 32 viewBox and the open space inside the wing.

## Terminal and installer

The terminal uses a six-column, two-line ASCII duck. Canonical source is
`pkg/brand/mark.txt`, embedded by Go.
The standalone installer has the same literal, enforced by a contract test.

Selected:

```text
<(o)__
 (___/
```

Alternatives explored:

```text
 __
<(o )___
 ( ._> /
  `---'
```

This silhouette is recognizable but too tall and detailed for a compact sidebar.

```text
<o)__/
```

The one-line variant is smaller but reads as punctuation rather than a duck at
small sizes. The selected two-line variant keeps a beak, head, back and hull
without cartoon detail, emoji, Unicode-width ambiguity or an image dependency.
