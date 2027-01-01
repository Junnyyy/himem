# Release himem

Use the [release workflow](https://github.com/Junnyyy/himem/actions/workflows/release.yml) for every release. Never push a tag yourself. Before the first release, [configure the repository](#set-up-the-repository-once).

## Release a version

1. Select **Run workflow** on `main`. To test a workflow change without publishing, select your branch instead.
2. Enter the next version, such as `v0.2.0`, and start the run.
3. When the run requests approval, check the commit and checksums in the summary.
4. Check the version carefully. Once you publish it, you can't reuse it. Select **Review deployments** and approve `release`.

To start the same run from a terminal, use `gh workflow run release.yml -R Junnyyy/himem -f version=v0.2.0`. You still need to approve the deployment.

## Recover a failed run

| Failure | Action |
|---|---|
| No tag yet | Fix the problem on `main`. Start a new run with the same version. |
| The tag exists but the release doesn't | Select **Re-run failed jobs** on the original run. After [30 days](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs), release the next version. |
| `publish` finds an existing draft | Delete that draft, then select **Re-run failed jobs** on the same run. |
| `publish` finds an existing public release | [Verify the published archive](#verify-the-published-archive). |
| The published files differ from the approved files | Remove the affected release. Investigate the change and publish the next version. |
| `publish` reports that the public release is still mutable | Enable immutable releases, then publish the next version. |

### Verify the published archive

Use [GitHub CLI 2.102.0](https://github.com/cli/cli/releases/tag/v2.102.0) or later. Replace `v0.2.0` with the published version throughout.

```sh
gh release download v0.2.0 -R Junnyyy/himem -p '*.tar.gz'
gh release verify-asset v0.2.0 himem_v0.2.0_darwin_arm64.tar.gz -R Junnyyy/himem
gh attestation verify himem_v0.2.0_darwin_arm64.tar.gz -R Junnyyy/himem --source-ref refs/heads/main \
	--signer-workflow Junnyyy/himem/.github/workflows/release.yml
```

If both checks pass, keep the release. If either check fails, remove the affected release, investigate who published it, and release the next version.

## Set up the repository once

Merge the workflow into `main` first. As the repository owner, run these steps in order. The [tag rules](design.md#how-a-release-is-made) apply to all deploy keys. Keep only one deploy key with write access.

1. Enable immutable releases.

	```sh
	gh api -X PUT repos/Junnyyy/himem/immutable-releases
	```

2. Require a pull request, passing CI, and one approval for `main`. Administrators can bypass checks and approval on a pull request.

	```sh
	gh api repos/Junnyyy/himem/rulesets --input - <<'EOF'
	{
		"name": "main takes pull requests",
		"target": "branch",
		"enforcement": "active",
		"conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
		"bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "pull_request"}],
		"rules": [
			{"type": "deletion"},
			{"type": "non_fast_forward"},
			{"type": "pull_request", "parameters": {
				"required_approving_review_count": 1,
				"dismiss_stale_reviews_on_push": true,
				"require_last_push_approval": true,
				"require_code_owner_review": false,
				"required_review_thread_resolution": false
			}},
			{"type": "required_status_checks", "parameters": {
				"strict_required_status_checks_policy": false,
				"required_status_checks": [
					{"context": "test", "integration_id": 15368},
					{"context": "guard", "integration_id": 15368}
				]
			}}
		]
	}
	EOF
	```

3. Restrict tag creation to deploy keys.

	```sh
	gh api repos/Junnyyy/himem/rulesets --input - <<'EOF'
	{
		"name": "only the release key creates a tag",
		"target": "tag",
		"enforcement": "active",
		"conditions": {"ref_name": {"include": ["~ALL"], "exclude": []}},
		"bypass_actors": [{"actor_id": null, "actor_type": "DeployKey", "bypass_mode": "always"}],
		"rules": [{"type": "creation"}]
	}
	EOF
	```

4. Block tag updates and deletions, including those by deploy keys.

	```sh
	gh api repos/Junnyyy/himem/rulesets --input - <<'EOF'
	{
		"name": "a tag stays",
		"target": "tag",
		"enforcement": "active",
		"conditions": {"ref_name": {"include": ["~ALL"], "exclude": []}},
		"rules": [{"type": "update"}, {"type": "deletion"}]
	}
	EOF
	```

5. Test the tag rule. This request must fail because the rule blocks tag creation. If it succeeds, stop and fix the rules before continuing.

	```sh
	gh api repos/Junnyyy/himem/git/refs -f ref=refs/tags/check \
		-f sha="$(gh api repos/Junnyyy/himem/commits/main --jq .sha)"
	```

6. Allow only GitHub actions pinned to a commit.

	```sh
	gh api -X PUT repos/Junnyyy/himem/actions/permissions \
		-F enabled=true -f allowed_actions=selected -F sha_pinning_required=true
	gh api -X PUT repos/Junnyyy/himem/actions/permissions/selected-actions \
		-F github_owned_allowed=true -F verified_allowed=false
	```

7. Restrict the `release` environment to `main` and require your approval.

	```sh
	gh api -X PUT repos/Junnyyy/himem/environments/release --input - <<EOF
	{
		"reviewers": [{"type": "User", "id": $(gh api user --jq .id)}],
		"deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}
	}
	EOF
	gh api repos/Junnyyy/himem/environments/release/deployment-branch-policies -f name=main -f type=branch
	```

8. Create the tag key last. Store the private key only in the `release` environment.

	```sh
	folder=$(mktemp -d)
	ssh-keygen -q -t ed25519 -N '' -C 'himem release tags' -f "$folder/key"
	gh repo deploy-key add "$folder/key.pub" --repo Junnyyy/himem --title 'release tags' --allow-write
	gh secret set RELEASE_TAG_KEY --repo Junnyyy/himem --env release < "$folder/key"
	rm -r "$folder"
	```

To rotate the key, delete `release tags` in repository settings. Repeat step 8.
