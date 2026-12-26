---
id: docs.ux.rules.rule_06
title: Destructive actions ask, with the one button system
type: rule
area: ux
status: active
summary: A destructive action asks through the shared confirm card, and every button wears the app's one rule set.
tags: [frontend, rules]
updated: 2026-12-23
rule_id: "ux.6"
---
# Destructive actions ask, with the one button system

The confirm card (`<dialog class="confirm-card">`) and the button system (`.studio-btn`; Settings' `.primary` `.secondary` `.danger` aliases) are ONE rule set each in `base.css` — never copy them into a component. The aliases are styled ONLY inside `.settings-content`: a pane anywhere else that uses them renders bare text. Outside Settings use `.studio-btn`, with `.primary` or `.danger`; a destructive action asks through the confirm card, Cancel taking focus when it opens.

Source: the UI constitution, "The shell is one control per job".
