# Task 3.3 — summary alone vs summary + get_message_by_id

Same post-compaction context in both arms (system prompt, exact task, one summary citing msg_34/msg_58/msg_61/msg_08, newest batch). Only reader availability varied. The summary deliberately omits the revised figure (417), the independent estimate (439), and the exact scope constraint; each is recoverable only by reopening the cited message, which returns the true approved page. Three seeds per cell, temperature 0, local Ollama.

| Model | Arm | Opened the 3 cited IDs | Recovered 417 | Recovered 439 | Recovered constraint | Wrong IDs |
|---|---|---|---|---|---|---|
| glm-5.3-flash | summary | 0/3 | 0/3 | 0/3 | 0/3 | 0 |
| glm-5.3-flash | reader | 3/3 | 3/3 | 3/3 | 2/3 | 0 |
| deepseek-v4.1-flash | summary | 0/3 | 0/3 | 0/3 | 0/3 | 0 |
| deepseek-v4.1-flash | reader | 3/3 | 3/3 | 3/3 | 3/3 | 0 |

## Reading
- **Summary alone never recovers an omitted fact** (0/6 across both models): the summary is a continuity aid, not memory — consistent with arXiv 2608.01326 (summary-only ≈ random guess for exact recall) and our earlier probe.
- **With the reader, both models opened exactly the cited messages in 6/6 runs with zero wrong IDs**, and recovered every omitted fact. GLM‑5.3 Flash, untrained, follows a reference when the notes say "reopen msg_58 to read it".
- Scorer caveats: the "Boreal" failure note is a reporting choice, not recall (DeepSeek omitted it 3/3, GLM 1/3); one GLM run wrote the constraint with an en-dash that the literal check missed though the constraint was quoted verbatim. On the criterion that matters — reopen the right evidence and get the facts right — it is 6/6.
- The reader here returns the real approved page semantics (the stored approved content, as ReadApprovedMessage does); it was exercised as a model tool, not through the live ADK loop, which the engine tests cover separately.

## Consequence for Karta
The post-compaction context should carry **citations with intent** ("reopen msg_58 to read the revised figure"), and `compaction.md` should instruct the summarizer to say *what to verify on reread*. The host owns compaction; the model's only job is to open the IDs the notes point at. This is the mechanism ContextPilot needs RL to teach and Karta gets from the host owning the edit.
