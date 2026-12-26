# Delegation handoff

Return your answer normally, or, if there are useful follow-ups or artifacts,
return a JSON object with `write_up` (the full answer string), `summary` (a
short string), `next_steps` (objects with `task` and `required`), and
`artifacts` (objects with `path` and `description`). Next steps are advisory.
Karta records the actual model, status, evidence outcome, and file checks;
do not provide these fields.
