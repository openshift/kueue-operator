---
name: bump-kueue-operator-version
description: Bumps the kueue-operator release version and supported OpenShift versions across bundle metadata, labels, and README documentation, regenerates the bundle, and opens the matching version bump PR in the ART ocp-build-data product branch. Use when preparing a new kueue-operator release or changing its supported OCP versions.
user-invocable: true
---

# Bump kueue-operator version

Bumps the kueue-operator version in all the necessary files, then bumps the matching version in ART's ocp-build-data so the downstream ART build produces the new version.

## Process

1. **Show to the user the current kueue-operator version defined in the files in the bundle folder**

2. **Ask the user the value of the new kueue-operator version using semver format and give examples**

3. **Ask the user the values of the OpenShift versions that the new kueue-operator version should support**

4. **Update any files that mentions the current kueue-operator version with the new kueue-operator version**

5. **Update any files that mentions the OpenShift versions with the new OpenShift version to be supported**

6. **Add the new kueue-operator and the OpenShift version to be supported in the README.md**

7. **Update the README.md with the go version define in the go.mod file**

8. **Update the kueue version in the README.md  with the branch defined in the .gitmodules file**

9. **Update the cpe LABEL with the new kueue-operator version**

10. **Run the command make bundle-generate**

11. **Open the kueue-operator version bump pull request** against the matching release branch (for example `release-1.4`). Example: https://github.com/openshift/kueue-operator/pull/3124

## Bump the matching version in ART ocp-build-data

The kueue z-stream version is also tracked in ART's build configuration (`openshift-eng/ocp-build-data`). It must be bumped to match the operator bump above, or ART will keep building the previous version. Open a second pull request there.

Example PR: https://github.com/openshift-eng/ocp-build-data/pull/15118

12. **Target the kueue product branch — never an OpenShift branch.** The branch is `kueue-<MAJOR>.<MINOR>` (for example `kueue-1.4` for any 1.4.z release). Do not target `openshift-X.Y` or `main`. For a brand-new minor line (for example the first `kueue-1.5` branch), the branch must first be created/onboarded by ART — ask in the #wg-art-lp-onboarding Slack channel before bumping.

13. **Bump the top-level `version:` field in `group.yml`** on that branch to the new z-stream version (for example `1.4.4` → `1.4.5`). For a z-stream within the same minor line this single line is the only change required.

14. **Leave the image `branch.target` values unchanged for a z-stream.** The `images/*.yml` configs point at the rolling `release-<MAJOR>.<MINOR>` branch (for example `release-1.4`), so ART rebuilds from its head. Confirm the new z-stream's fixes are merged to that upstream branch before the build runs.

15. **Open the PR against `openshift-eng/ocp-build-data` with base `kueue-<MAJOR>.<MINOR>`.** The required check is `ci/prow/art-build-data-validation`; once it is green and an ART approver adds `/lgtm` + `/approve`, Tide merges it automatically.
