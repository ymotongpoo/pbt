# Contributing to pbt

Thank you for your interest in pbt. Bug reports and feature proposals are
welcome as issues at any time. Pull requests have three rules:

1. A pull request resolves an open issue that has the `pr-ready` label.
2. A pull request declares the AI models that helped to write it, and
   their reasoning levels.
3. A person understands the pull request, and the description says what
   that person did.

An automated check closes a pull request that breaks rule 1 or rule 2. A
machine cannot check rule 3, so the maintainer checks it.

## Open an issue first

Report a bug or propose a feature in an
[issue](https://github.com/ymotongpoo/pbt/issues). A good bug report has a
reproducer, the version of pbt and the version of Go. You do not need a
pull request to get a bug fixed.

## Send a pull request only for a `pr-ready` issue

The maintainer adds the
[`pr-ready`](https://github.com/ymotongpoo/pbt/labels/pr-ready) label to
an issue when its design is settled and a pull request from outside the
project is welcome. An issue without the label is not open for pull
requests. The maintainer may already work on it, or its design may still
change.

- Link the issue in the description with a closing keyword, such as
  `Fixes #123` or `Closes #123`. `Refs #123` does not count.
- Every issue that the description links this way must be open and must
  have the `pr-ready` label.
- To work on an issue without the label, say so in the issue and wait for
  the label. Do not open the pull request first.
- This rule has no exception for small changes. For a typo or a broken
  link, open an issue.

A pull request that breaks this rule is closed without a review of its
code.

## Declare the AI that you used

You may use AI tools to write a pull request. You must declare them. The
pull request template has an "AI disclosure" section with two lines:

```markdown
- AI model: claude-fable-5-2
- Reasoning level: high
```

- **AI model** names every model that wrote or reviewed a part of the pull
  request: code, tests, documentation or the description. Give the exact
  name or ID of the model, not only the name of the product. Separate
  several models with commas.
- **Reasoning level** gives the reasoning or effort setting of each model.
  Write `default` if you did not change the setting, and `not applicable`
  if the tool has no such setting.
- If no AI tool took part, write `AI model: none`.

The automated check closes a pull request when the declaration is missing
or empty. The check cannot tell whether a declaration is true, so the
maintainer also closes a pull request that shows undeclared AI use.

## A person must understand the pull request

With or without AI, a person answers for every line of a pull request.
Before you open it, read the whole change, run it, and make sure that you
can explain it. This rule also applies when an AI tool wrote all of the
change, and when an agent opens the pull request for you.

The "AI disclosure" section of the template has a third line:

```markdown
- Human contribution: I wrote the tests, read the rest and ran the checks of AGENTS.md.
```

- **Human contribution** says what a person did: the parts that the person
  wrote, the parts that the person read, and the checks that the person
  ran.
- A review by an AI tool does not replace the review by a person.
- If no person read and understood the change, do not open the pull
  request.

The automated check does not read this line. The maintainer asks when the
line is missing or unclear, and closes the pull request if no person
answers for the change.

## What the automated check does

The workflow [`pr-gate`](.github/workflows/pr-gate.yml) runs when you open
a pull request, edit its description or reopen it.

- If the pull request breaks a rule, the check posts a comment with the
  reasons and closes the pull request.
- To correct the description, edit it. The check runs again after each
  edit and reopens the pull request when it passes. Do not open a second
  pull request for the same change.
- The check does not apply to pull requests from the maintainer and the
  collaborators of the repository.
- The check does not run when an issue gets the `pr-ready` label. If the
  label arrives after the check closed your pull request, ask in the pull
  request, and a maintainer reopens it.
- A maintainer can exempt one pull request with the `skip-pr-gate` label.

## Before you open the pull request

- Fill in the [pull request template](.github/PULL_REQUEST_TEMPLATE.md).
  Keep the pull request to a single concern.
- Run the checks in the "Build and test" section of
  [AGENTS.md](AGENTS.md). CI runs the checks of the root module only, so
  run the checks of `examples/` and `bench/` yourself.
- Follow the conventions in [AGENTS.md](AGENTS.md): the SPDX header on
  every Go file, Conventional Commits, and the list of documents to update
  after an API change.
- Add a test that fails without your change.

## If you are a coding agent

These rules apply to you. Read [AGENTS.md](AGENTS.md) first. Before you
open a pull request, check that the issue has the `pr-ready` label. If it
does not, stop and tell the person that you work for. In the "AI
disclosure" section, give your own model ID and reasoning level.

A person must read and understand the change before you open the pull
request. Show the change to the person that you work for, and ask what
that person wrote, read and ran. Write the answer on the
`Human contribution:` line. Do not write that line from a guess. If no
person read the change, do not open the pull request.
