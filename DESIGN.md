---
name: letsreview
description: Local code review organized by business capability.
colors:
  background: "#0d0d0f"
  surface: "#131316"
  raised: "#1b1b1f"
  border: "#3a3a41"
  foreground: "#ececee"
  secondary: "#b4b4bc"
  primary: "#62dfaa"
  selection: "#60a5fa"
  thread: "#cbb6ff"
  warning: "#efbd6b"
  deletion: "#ff9797"
rounded:
  control: "6px"
  panel: "8px"
---

## Overview

Review changes by business outcome. Use the approved three-pane review composition, familiar file navigation and restrained dark surfaces. Name layers for what changes for people, never for classes, packages or infrastructure. Keep technical identifiers in code, file paths and evidence.

## Colors

Use Tailwind ink and txt scales. Mint marks affirmative actions, blue indicates navigation, lavender connects feedback to a range, amber calls for human judgment. Preserve addition and deletion signs alongside color. Never convey status with color alone.

## Typography

Use the interface sans stack at 14px for prose, 12px for secondary information, 18–20px semibold for layer titles. Reserve monospace for code and technical identifiers. Use tabular counts. Keep mobile inputs at least 16px.

## Layout

Left: Layers and Files tabs, filter, review progress, active row and persistent tools. Center: collapsible layer explanation, concrete human checks linked to evidence, file headers and canvas diff. Right: synchronized hunk explanations. Preserve code width by collapsing peripheral panes on narrow screens. Use flex for one-dimensional layout and 4, 8, 12, 16, 24px spacing.

## Elevation & Depth

Separate panes with fine borders and tonal steps. Reserve shadows for transient overlays. Keep the code surface uninterrupted.

## Shapes

Use modest corner radii on inputs and threads. Circular controls denote decisions or progress. Avoid decorative pills.

## Components

- Show signed additions and deletions for each layer. Mark reviewed items with a check. Keep outstanding comments distinct from findings.
- Place a single composer immediately after the selected range. Show the range explicitly. Preserve native scrolling and selectable code.
- Swipe review: always-visible exit above, reject, optional comment and approve below. Protect vertical scrolling and horizontal code panning from accidental decisions. Support keyboard, undo, safe areas and reduced motion.
- Swipe review shows surrounding code dimmed around the card's hunk. The AI explanation lives in a compact bar under the code and opens as a floating, scrollable panel over the code without pushing the layout. Comment counts are small lavender badges at the start of the line gutter.
- Page header actions sit on the title row. A state action such as "Review latest" is one small outlined button, with no sentence beside it; the reason lives in its tooltip and the Stale badge.
- Controls share one spec (`control`, `quietControl`, `segment` in `ui/kit.tsx`): 32px tall on desktop and 44px for touch, 6px radius, 12px text, 13–16px icons, `ink-600` border. Segmented groups have the same outer height. Gaps between controls are 8px.
- The primary action is mint: outlined on desktop, filled on phones. Lavender tint marks generating into an empty state.
- The layer page's header, toolbar and Diagrams tab share one side gutter: 12px on phones, 16px from `sm`.
- Explain the impact and the specific decision requiring human judgment. Keep evidence separate from inference. Focus graphs on relevant relationships and avoid crossing labels.

## Do's and Don'ts

Use visible focus, descriptive controls, 44px touch targets and readable contrast. Verify phone and desktop layouts. Never silently approve a hunk or treat a heuristic as proof.
