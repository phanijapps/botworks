# Delete wards

## Why

Wards cannot currently be deleted from Karta. Users need an explicit way to remove a ward and its associated research history together.

## What Changes

- Add a confirmed ward deletion action that permanently removes the ward directory and its associated sessions, including its warden.
- Reject deletion while relevant work is active and report failures without silently losing unrelated data.
- Fix the JSON content type on the request that creates an empty ward's warden.
- Amend the vault's read-only constitution to permit this explicit user-requested operation.

## Capabilities

### Modified Capabilities

- `ward-vault`: support explicitly confirmed removal of a ward and its files.
- `ward-v2`: remove the ward's associated sessions, including its warden.

## Impact

The daemon's API contract, generated clients, ward vault and session store, and the frontend ward management and session navigation surfaces change. Existing ward data is not removed by installing the feature; deletion occurs only upon an explicit user action.
