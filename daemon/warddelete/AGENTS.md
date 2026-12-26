# warddelete

Coordinates explicit ward deletion across the user vault and the session database.
Only the daemon calls it, under exclusive vault admission. A journal records
the commit decision so recovery runs before the vault is opened to work.

Since knowledge-graph R3 the coordinator carries `ForgetMemory`: once
`CommitWardDeletion` has removed the sessions, the ward's MEMORY realm goes
too (`ward:<name>`), on the live path and — when a crash left a committed
deletion in the journal — on recovery. The server binds it when alaya is;
without memory it is nil and nothing is forgotten.
