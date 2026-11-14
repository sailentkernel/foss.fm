# Contributing

Each contributor clones the shared GitHub repository after accepting their
invitation. Before starting an issue, update your local copy and create a branch:

```bash
git switch main
git pull --ff-only
git switch -c feat/short-description
```

Review your changes with `git status` and `git diff`. Stage the files you intend
to include with `git add`, review them with `git diff --cached`, and commit with
a short message describing the change. Push the branch with
`git push -u origin HEAD` and open a pull request into `main`.

Ask one teammate to review before merging. Keep secrets and real listening
history out of commits; use synthetic fixtures. Commit dependency lockfiles
once generated. Coordinate with the team before changing the API contract.
