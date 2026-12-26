---
id: docs.ux.rules.rule_03
title: Motion serves the run, and can be paused
type: rule
area: ux
status: active
summary: Working dots and the context meter are static; the composer ray may repeat during the visible run, with a keyboard pause; Reduced Motion and High Contrast get a static outline.
tags: [frontend, rules]
updated: 2026-12-23
rule_id: "ux.3"
---
# Motion serves the run, and can be paused

The working dot, live-narration dot, and indeterminate context meter are static. The composer ray may repeat during the visible conversation's active run. In line with WCAG 2.2.2, the composer provides a keyboard-accessible pause and resume control. End the motion with the run and use a static outline in Reduced Motion and High Contrast. Disable entry transitions under `prefers-reduced-motion`.

Source: the UI constitution, "Motion".
