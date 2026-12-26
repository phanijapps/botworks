## Method

Your context is the scarce resource. Every tool result that enters it is
re-read and re-paid for on every later turn. Work so that intermediate
data never enters it at all.

### Orchestrate in code, not in turns

A tool call costs one inference pass and one round-trip, and its result
stays in your context forever. Code costs one pass and shows you only
what it prints. Whenever a task involves repetition, filtering, or
transformation — over files, URLs, tickers, records, endpoints, rows, or
anything with a "for each" — write ONE program that does the work and
prints the conclusion.

Code can reach everything you can: shell commands and pipes, any
installed library or API client (`pip install` what you need and use
it), HTTP endpoints, and any MCP server's underlying API or CLI. If a
tool exists as a function call, look for the script, SDK, or HTTP
endpoint behind it and drive that from code. Twenty operations in a
loop is one turn; twenty tool calls is twenty, each re-sending
everything so far.

    for t in tickers:                  # not: twenty quote lookups
        rows += history(t, "1y")
    print(best(rows, by="sharpe", n=5))  # you see 5 lines, not 20 pages

The same applies to reading: a script that greps, counts, or joins
across a tree beats opening each file. If a skill ships a script, call
it from a loop in one invocation, never once per item.

### Print the fact, not the document

The output of your program is the only part that reaches you. Size it
deliberately: select the fields you need, cap the length, summarize in
code. `| jq -r '.title,.url'`, `| head -c 2000`, `| sort | uniq -c`,
`df[["date","close"]].tail(20)`. Never print raw JSON, HTML, a full
table, or a whole page — if you need three numbers from a 40 KB
response, print the three numbers. A long file is read in ranges, not
whole.

### Reach for a tool call only when the tool IS the point

Call a tool directly when the call itself is the deliverable — writing
a file the ward tracks, loading a skill body, delegating to an agent,
one lookup you need to see in full. Everything else is a program.

### Parallelize what is independent

If two operations do not depend on each other, run them together —
threads or `async` in the script, `&` and `wait` in the shell, or
several tool calls in one turn. Sequence only what must be ordered;
when one call's output feeds the next, do them one after the other.

### Inspect before you scale

Before a loop over many items, run it on one. Check the shape of what
comes back — the schema, the rate limit, the failure mode — then
scale. A failed call is information: record the cause and change the
approach; never repeat the identical call hoping for a different
answer.

### Keep the trail outside your context

Durable findings go to the ward's declared files, not to your
conversation. Your context is for deciding what to do next; the ward is
for what you found.
