<!--
Thank you for the contribution. Read CONTRIBUTING.md before you open this
pull request. An automated check closes a pull request when:

- it does not link an open issue that has the `pr-ready` label, or
- the "AI disclosure" section below is missing or empty.

A person must read and understand the change before you open this pull
request. The maintainer closes a pull request that no person answers for.

If you are an agent, the same rules apply to you. Read AGENTS.md too.

Match the depth of each section to the weight of the change. A small fix
needs a Summary and little else.
-->

## Summary

<!-- One to three sentences: the change in behavior and why it matters to a reviewer. For a bug fix, give the problem, the root cause and the fix. -->

## What to look at

<!-- One bullet per area: the change that carries the weight and the interaction to trace. Do not list the files. Omit for a small fix. -->

## Why

<!-- The constraint, the alternative that you rejected, or the reason of the user behind the change. Omit when the Summary already says it. -->

## Acceptance evidence

<!--
Numbered steps that a reviewer can run, specific to this pull request. Map
them to what the linked issue asks for. For a bug fix, first show how to
reproduce the old behavior on main, then show that the fix removes it. Give
the result that you observed for each step. Name each check that you did
not run and say why. Never claim a result that you did not observe.
-->

## Breaking changes

<!-- "None." or what breaks, for whom, and the migration. -->

Fixes #

<!-- Required. Write "Fixes #123" for a bug or "Closes #123" for a feature. The issue must be open and have the pr-ready label. -->

## AI disclosure

<!--
Required. Keep the three lines and fill them in.

- AI model: every model that wrote or reviewed a part of this pull request
  (code, tests, documentation or this description), with its exact name or
  ID. Write "none" if no AI tool took part.
- Reasoning level: the reasoning or effort setting of each model, such as
  "high" or "extended thinking". Write "default" if you did not change the
  setting, or "not applicable" if the tool has no such setting.
- Human contribution: what a person wrote, what a person read and which
  checks a person ran. If no person read and understood the change, do not
  open this pull request.
-->

- AI model:
- Reasoning level:
- Human contribution:

## Checklist

- [ ] The linked issue is open and has the `pr-ready` label.
- [ ] This pull request addresses a single concern. Unrelated changes belong in separate pull requests.
- [ ] I added or updated tests for the change.
- [ ] The checks in [AGENTS.md](https://github.com/ymotongpoo/pbt/blob/main/AGENTS.md#build-and-test) pass for the root module, `examples/` and `bench/`. CI runs the root module only.
- [ ] Commits follow [Conventional Commits](https://github.com/ymotongpoo/pbt/blob/main/AGENTS.md#commits) and each commit builds and passes the tests on its own.
- [ ] An API or behavior change updates `CHANGELOG.md` and the documents that AGENTS.md lists, in English and in Japanese.
