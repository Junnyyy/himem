# Release himem

[How a release is made](design.md#how-a-release-is-made) explains why the workflow has these steps.

## Release a version

1. Open [the release workflow](https://github.com/Junnyyy/himem/actions/workflows/release.yml) and select **Run workflow**.
2. Keep the branch `main`, enter the next version, such as `v0.2.0`, and start the run.
3. Wait until the run asks for a review. Its summary shows the commit and the checksums.
4. Select **Review deployments**, and approve `release`. You cannot take back a published version.

To do the same in a terminal, run `gh workflow run release.yml -R Junnyyy/himem -f version=v0.2.0`.

To try a change to the workflow, run it on your branch. That run builds and packages himem, and releases nothing.

## Repair a run that failed

- **Before the tag exists.** Correct the fault on `main`, then start a new run with the same version.
- **After the tag exists.** Select **Re-run failed jobs** in the same run. A new run refuses a version that has a tag. GitHub allows a re-run for 30 days. After that, release the next version.
- **`publish` says that a release exists already, and it is a draft.** A stopped run left it. Delete the draft, then select **Re-run failed jobs**.
- **`publish` says that a release exists already, and it is public.** Download its archive and check it as below, with `gh` 2.102.0 or later. If both commands pass, the release is good, and only the last check of the run failed. If one fails, delete the release, find out who made it, and release the next version.

	```sh
	gh release download v0.2.0 -R Junnyyy/himem -p '*.tar.gz'
	gh release verify-asset v0.2.0 himem_v0.2.0_darwin_arm64.tar.gz -R Junnyyy/himem
	gh attestation verify himem_v0.2.0_darwin_arm64.tar.gz -R Junnyyy/himem --source-ref refs/heads/main \
		--signer-workflow Junnyyy/himem/.github/workflows/release.yml
	```

- **`publish` shows a difference in the files.** Somebody changed the release while it was a draft. Delete the release, find out who did it, and release the next version.
- **`publish` says that the files can still be changed.** The release is public. Turn on immutable releases as below, then release the next version.

## Set up the repository once

The owner of the repository runs these commands, in this order. Merge the workflow into `main` first. The GitHub rule for tags names no single key, so do not add another deploy key with write access.

1. Make every new release immutable:

	```sh
	gh api -X PUT repos/Junnyyy/himem/immutable-releases
	```

2. Let a change reach `main` only through a pull request that passed CI and that another person approved. As an administrator, you can merge a pull request without both:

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

3. Let only a deploy key create a tag:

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

4. Let nobody move or delete a tag:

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

5. Check that you cannot create a tag by hand. This command must fail:

	```sh
	gh api repos/Junnyyy/himem/git/refs -f ref=refs/tags/check \
		-f sha="$(gh api repos/Junnyyy/himem/commits/main --jq .sha)"
	```

6. Let workflows use only actions of GitHub, each named by a commit:

	```sh
	gh api -X PUT repos/Junnyyy/himem/actions/permissions \
		-F enabled=true -f allowed_actions=selected -F sha_pinning_required=true
	gh api -X PUT repos/Junnyyy/himem/actions/permissions/selected-actions \
		-F github_owned_allowed=true -F verified_allowed=false
	```

7. Create the `release` environment. It takes only `main`, and you approve each run:

	```sh
	gh api -X PUT repos/Junnyyy/himem/environments/release --input - <<EOF
	{
		"reviewers": [{"type": "User", "id": $(gh api user --jq .id)}],
		"deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}
	}
	EOF
	gh api repos/Junnyyy/himem/environments/release/deployment-branch-policies -f name=main -f type=branch
	```

8. Make the key that pushes tags. Do this last, because no release can start without it. The private half stays only in the environment:

	```sh
	folder=$(mktemp -d)
	ssh-keygen -q -t ed25519 -N '' -C 'himem release tags' -f "$folder/key"
	gh repo deploy-key add "$folder/key.pub" --repo Junnyyy/himem --title 'release tags' --allow-write
	gh secret set RELEASE_TAG_KEY --repo Junnyyy/himem --env release < "$folder/key"
	rm -r "$folder"
	```

To replace the key, delete the deploy key `release tags` in the settings of the repository, then repeat step 8.
