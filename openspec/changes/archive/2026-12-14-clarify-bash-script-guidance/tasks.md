## 1. Update and verify the descriptions

- [x] 1.1 Revise model-facing Bash guidance and clarify the command field.
- [x] 1.2 Verify the advertised metadata and compare task success, Bash calls, and model requests with a local model.

The ward skill lookup passed with both descriptions on local `qwen3-vl:latest`, with one Bash call and two model requests per run. A compound task combining skill lookup and a two-file line count produced no successful pair, so the comparison establishes no reduction in calls.
