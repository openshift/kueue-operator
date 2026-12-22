# Adding Upstream Kueue Patches

## Overview

The kueue-operator carries the upstream kueue code as a git submodule at `upstream/kueue/src/`. When downstream changes to the upstream code are needed (e.g., test fixes for OCP-specific behavior), they are maintained as carry patches in `upstream/kueue/patch/`.

This guide explains when and how to add carry patches, so that OCP-specific modifications stay separate from the upstream submodule pointer and can be rebased cleanly across upstream version bumps.

## When to Use a Carry Patch

Use a carry patch when you need to modify upstream kueue code for OCP compatibility **without changing the submodule pointer**. Common scenarios include:

- **PSA enforcement**: Fixing tests that fail under OCP's Pod Security Admission restricted profile (e.g., adding security contexts to test pods).
- **Namespace name differences**: Adapting hardcoded namespace names in upstream tests to match OCP operator-managed namespace conventions.
- **Skipping OCP-managed configurations**: Skipping test setup steps that configure resources already managed by the kueue-operator (e.g., admission fair sharing configuration).
- **Operator availability checks**: Skipping or adjusting checks for operators (JobSet, LeaderWorkerSet) whose installation differs on OCP.
- **Metrics access**: Using OCP-specific certificate secret names or adjusting timeouts for metrics collection in e2e tests.

**Do not** use a carry patch when the fix belongs upstream. If the change is not OCP-specific, contribute it to the upstream [kubernetes-sigs/kueue](https://github.com/kubernetes-sigs/kueue) repository instead.

## Patch Infrastructure

### Directory layout

```
upstream/kueue/
  patch/
    README.md              # Documents each patch's purpose
    e2e.patch              # Example: e2e test adjustments
    test_util_e2e.patch    # Example: test utility adjustments
  src/                     # Git submodule checkout of upstream kueue
  utils.sh                 # Shell helpers including apply_patches()
```

### How patches are applied

Patches are applied by the `apply_patches()` function in `upstream/kueue/utils.sh`:

```bash
apply_patches() {
  for patch in patch/*.patch; do
    pushd src >/dev/null
    # Check if patch is already applied (reverse-apply succeeds)
    if git apply --check --reverse ../"$patch" 2>/dev/null; then
      echo "Skipping $patch (already applied)"
    else
      echo "Applying $patch"
      git apply ../"$patch" || {
        echo "Error: Failed to apply $patch — patch may need updating after a submodule sync"
        popd >/dev/null
        return 1
      }
    fi
    popd >/dev/null
  done
}
```

Key details:
- Patches are applied using `git apply` inside the `src/` submodule directory.
- The function iterates over `patch/*.patch` in **alphabetical filename order**.
- Before applying, it checks reverse-apply (`git apply --check --reverse`) to skip patches that are already applied.
- If a patch fails to apply, the function returns an error immediately.

## Step-by-Step Instructions

All paths below are relative to the **repository root** unless noted otherwise. Each step states the working directory it expects.

### 1. Initialize the submodule and apply existing patches

```bash
# Working directory: repo root
git submodule update --init upstream/kueue/src

cd upstream/kueue/
source utils.sh && apply_patches
```

This ensures your `src/` working tree has all existing patches applied, so your new changes build on the correct baseline.

### 2. Save the baseline state

Stage all current changes so that the post-patch state becomes the baseline. This way, `git diff` later will capture **only** your new changes rather than re-including previously applied patches:

```bash
# Working directory: upstream/kueue/src/
cd src/
git add .
```

### 3. Make your changes in `src/`

Edit the files you need to change inside `src/`. For example:

```bash
# Working directory: upstream/kueue/src/
vi test/e2e/singlecluster/some_test.go
```

If you are adding **new files** (not just modifying existing ones), intent-to-add them so that `git diff` includes their content:

```bash
# Working directory: upstream/kueue/src/
git add -N path/to/new_file.go
```

### 4. Generate the patch file

From inside `src/`, generate a patch of **only your new changes** against the staged baseline:

```bash
# Working directory: upstream/kueue/src/
git diff > ../patch/your_descriptive_name.patch
```

> **Note on patch ordering:** Patches apply in alphabetical filename order. If your patch depends on changes from an existing patch (e.g., it modifies a file already changed by `e2e.patch`), choose a filename that sorts **after** the patches it depends on. This guarantees the prerequisite patches are applied first, and your patch's context lines match the post-patch state.

### 5. Verify the patch applies cleanly in sequence

Reset `src/` to its clean state, then re-run all patches to confirm everything applies in the correct order:

```bash
# Working directory: upstream/kueue/src/
git checkout .

# Working directory: upstream/kueue/
cd ..
source utils.sh && apply_patches
```

All patches (including your new one) must apply without errors. If your patch fails, it likely has a context conflict with an earlier patch; see [Important Considerations](#important-considerations) below.

### 6. Document the patch

Add a section to `upstream/kueue/patch/README.md` describing what your patch does and why:

```markdown
## your_descriptive_name.patch

Brief description of what the patch changes and why it is needed
for OCP compatibility.
```

### 7. Commit only the patch file and README update

Stage **only** the new `.patch` file and the `README.md` update from the **repo root**. **Do not** commit submodule pointer changes (changes to `upstream/kueue/src`):

```bash
# Working directory: repo root
cd ../../   # back to repo root from upstream/kueue/
git add upstream/kueue/patch/your_descriptive_name.patch
git add upstream/kueue/patch/README.md
git commit -s -S -m "NO-JIRA: Add your_descriptive_name carry patch

Description of why this patch is needed.

UPSTREAM: <carry>: description of the carry patch"
```

## Commit Conventions

- **Prefix**: Use `UPSTREAM: <carry>:` in the commit message body or `NO-JIRA:` prefix in the subject line for carry patch commits.
- **DCO sign-off**: Required on all commits. Use `git commit -s` to add the `Signed-off-by:` trailer automatically.
- **GPG signing**: Required. Use `git commit -S` to sign commits.
- **Scope**: Commit only the `.patch` file and `README.md` update. Never commit submodule pointer changes alongside patches.

## Important Considerations

### Alphabetical ordering matters

Patches apply in alphabetical filename order (shell glob expansion of `patch/*.patch`). If your patch modifies a file already patched by an existing patch, you **must** generate your patch after applying the existing ones so that line numbers and context lines match the post-patch state. Choose a filename that sorts after any patch your new patch depends on to ensure correct application order.

### Rebasing after a submodule sync

After a submodule sync (upstream kueue version bump), all patches may need rebasing. Run `apply_patches` after the sync to verify:

```bash
# Working directory: upstream/kueue/
cd upstream/kueue/
source utils.sh && apply_patches
```

If any patch fails, it needs to be regenerated against the new upstream code:

1. Apply patches one at a time, stopping before the broken one.
2. Manually apply the intent of the broken patch to the new code.
3. Stage the pre-existing state (`git add .`), make the fix, then regenerate the patch with `git diff`.
4. Continue applying remaining patches and repeat if needed.

### Keep patches minimal and focused

- One logical change per patch file.
- Avoid sweeping changes that touch many files; they are harder to rebase.
- If you need multiple independent changes, create separate patch files.

### Name patches descriptively

Use names that describe the purpose of the patch:

| Good | Bad |
|------|-----|
| `metrics_pss_security_context.patch` | `fix1.patch` |
| `e2e_skip_jobset_check.patch` | `update.patch` |
| `test_util_namespace_labels.patch` | `my_changes.patch` |

### Testing your changes

After creating a patch, run the upstream e2e tests to verify your changes work:

```bash
# Working directory: repo root
make e2e-upstream-test
```

This runs the upstream Kueue e2e suite (with patches applied) against the current OpenShift cluster.

## Existing Patches

For descriptions of each currently maintained patch, see [`upstream/kueue/patch/README.md`](../upstream/kueue/patch/README.md).
