# warddelete

Coordinates explicit ward deletion across the user vault and the session database.
Only the daemon calls it, under exclusive vault admission. A journal records
the commit decision so recovery runs before the vault is opened to work.
