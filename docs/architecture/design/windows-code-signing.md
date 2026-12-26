---
id: docs.architecture.design.windows-code-signing
title: Windows code signing
type: design
area: architecture
status: active
summary: Botworks is distributed under the MIT license.
tags: [reference, skills, desktop, frontend, agent, release]
updated: 2026-12-20
---
# Windows code signing

## Status

Botworks is distributed under the MIT license. The existing Windows release
workflow builds, tests, and publishes the ZIP and NSIS setup executable on
GitHub-hosted Windows runners. Public releases are currently unsigned.
Application to the SignPath Foundation is pending. No signature or approval
from SignPath is claimed.

The free open-source signing program is the proposed signing service.
[SignPath Foundation](https://signpath.org/) describes its requirements in
[its terms](https://signpath.org/terms).

## Code signing policy

The repository maintainer [phanijapps](https://github.com/phanijapps) is the
current committer, reviewer, and intended release-signing approver. Actual
approval and account roles must be configured with SignPath before the first
signed release. External contributions are reviewed before merging. Every
signed release will require an approval from the project maintainer.
Maintainers must use multifactor authentication for GitHub and SignPath.

The [privacy policy](../../product/privacy.md) explains the information Botworks
stores locally and the external requests initiated by its configured
capabilities. The [installation instructions](../../../README.md#uninstall)
describe software removal.

After enrollment, publish the required SignPath attribution and link this
policy from signed release pages.

## Release pipeline after approval

1. Build the Botworks-owned Windows executables on the GitHub-hosted runner.
   Set the product name and the same version resource on each executable.
   Include third-party runtime libraries with their own provenance and
   licenses, and preserve upstream signatures.
2. Upload the unsigned Botworks executables as an Actions artifact and
   submit it through the official SignPath GitHub Action using a scoped
   submission token. Require the release approver to authorize signing.
3. Verify the resulting Authenticode signatures. Package the signed
   executables in the ZIP, compute the ZIP checksum, and build the NSIS
   installer from that exact verified package.
4. Upload the setup executable as a separate signing artifact, approve
   the signing request, verify its Authenticode signature and then compute
   its final SHA256 checksum.
5. Run the existing Windows clean installation, update, and failure tests
   with the signed installer. Only publish verified signed artifacts when
   signing is enabled. A failed signature or rejected request must fail
   the release.

The SignPath configuration should cover the three Botworks-owned program
executables and the setup executable. Upstream LadybugDB and OpenSSL
binaries are distributed under their original licenses and will retain their
upstream signatures where available.

The [GitHub integration](https://docs.signpath.io/trusted-build-systems/github)
requires an approved SignPath organization, project, artifact configuration,
signing policy and CI submission credential. Keep credentials in GitHub
Actions secrets.

## Application details

- Project: Botworks
- Repository: https://github.com/phanijapps/karta
- License: MIT
- Releases: https://github.com/phanijapps/karta/releases
- Build pipeline: https://github.com/phanijapps/karta/actions/workflows/windows-release.yml
- Maintainer: https://github.com/phanijapps
- Product: local-first AI agent workspace for desktop and web, with local
  conversation history, configurable models, skills and generated artifacts.

The maintainer must submit the project for review and accept the service
terms. SignPath evaluates eligibility and reputation before approving
projects.
