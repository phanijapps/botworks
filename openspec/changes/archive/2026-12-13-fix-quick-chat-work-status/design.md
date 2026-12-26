## Context

The Work tab reads the state API. Quick Chat owns its exchange outside the research engine.

## Goals / Non-Goals

Make Quick Chat execution status agree with the persisted outcome. Keep recovery limited to conclusively completed exchanges affected by the old roster logic.

## Decisions

Commit the final transcript row and terminal execution together before publishing the existing event. Keep engine reconciliation scoped to research. At boot, repair only chat roots interrupted by the known roster error whose last root transcript row is a final assistant answer saved after the interruption. The reused root could otherwise be associated with an earlier reply. Use transcript timestamps for the recovered exchange.
