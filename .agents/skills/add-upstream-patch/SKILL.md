---
name: add-upstream-patch
description: Creates a carry patch for OCP-specific modifications to upstream Kueue code in upstream/kueue/patch/, verifies it applies cleanly, documents it in README.md, and prepares a commit. Use when asked to add a carry patch, fix upstream tests for OCP, or apply OCP-specific modifications to the upstream submodule code.
user-invocable: true
---

# Add Upstream Patch

Add an OCP-specific carry patch to the upstream Kueue submodule and prepare a commit.

Carry patches live in `upstream/kueue/patch/` and modify the upstream code in `upstream/kueue/src/`
without changing the submodule pointer. They are applied in alphabetical filename order by
`apply_patches()` in `upstream/kueue/utils.sh`.

For full background and rationale, see [docs/adding-upstream-patches.md](../../../docs/adding-upstream-patches.md).

## Process

### 1. Initialize the submodule and apply existing patches

```bash
# Working directory: repo root
git submodule update --init upstream/kueue/src

cd upstream/kueue/
source utils.sh && apply_patches
```

### 2. Save the baseline state

Stage all current changes so `git diff` later captures only your new modifications:

```bash
# Working directory: upstream/kueue/src/
cd src/
git add .
```

### 3. Make changes in src/

Edit the upstream files that need OCP-specific modifications. Common scenarios:

- **PSA enforcement**: Add `securityContext` fields to test pods for restricted profile compliance.
- **Namespace differences**: Adapt hardcoded namespace names to OCP conventions.
- **Operator availability**: Skip or adjust checks for operators (JobSet, LeaderWorkerSet) whose installation differs on OCP.
- **Metrics access**: Use OCP-specific certificate secret names or adjust timeouts.

If adding new files, intent-to-add them so `git diff` includes their content:

```bash
# Working directory: upstream/kueue/src/
git add -N path/to/new_file.go
```

### 4. Generate the patch

From inside `src/`, generate a unified diff of only the new changes:

```bash
# Working directory: upstream/kueue/src/
git diff > ../patch/your_descriptive_name.patch
```

Choose a descriptive filename (e.g., `metrics_pss_security_context.patch`, not `fix1.patch`).
If the patch depends on an existing patch, pick a name that sorts **after** it alphabetically.

### 5. Verify the patch applies cleanly

Reset and re-run all patches to confirm everything applies in the correct order:

```bash
# Working directory: upstream/kueue/src/
git checkout .

# Working directory: upstream/kueue/
cd ..
source utils.sh && apply_patches
```

All patches must apply without errors. If the new patch fails, it likely has a context
conflict with an earlier patch — regenerate it after applying the prerequisite patches.

### 6. Document the patch

Add a section to `upstream/kueue/patch/README.md` describing what the patch changes and why:

```markdown
## your_descriptive_name.patch

Brief description of what the patch changes and why it is needed
for OCP compatibility.
```

### 7. Commit only the patch and README

Stage only the new `.patch` file and `README.md` update from the repo root.
**Never commit submodule pointer changes** (`upstream/kueue/src`):

```bash
# Working directory: repo root
cd ../../
git add upstream/kueue/patch/your_descriptive_name.patch
git add upstream/kueue/patch/README.md
git commit -s -S -m "NO-JIRA: Add your_descriptive_name carry patch

Description of why this patch is needed.

UPSTREAM: <carry>: description of the carry patch"
```

### 8. Verify tests pass

Run the upstream e2e tests to confirm the patched code works:

```bash
# Working directory: repo root
make e2e-upstream-test
```
