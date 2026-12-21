// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

// pr-gate checks the two rules of CONTRIBUTING.md that a machine can check:
// a pull request links an open issue that has the pr-ready label, and its
// description declares the AI tools that helped to write it. The workflow
// .github/workflows/pr-gate.yml runs it with pull_request_target, so it
// reads the description from the event and never runs code from the pull
// request.
'use strict';

const READY_LABEL = 'pr-ready';
const SKIP_LABEL = 'skip-pr-gate';
const BOT_LOGIN = 'github-actions[bot]';
const MARKER_CLOSED = '<!-- pr-gate: closed -->';
const MARKER_PASSED = '<!-- pr-gate: passed -->';
// People with these associations maintain the repository, and the gate
// does not apply to them.
const EXEMPT_ASSOCIATIONS = new Set(['OWNER', 'MEMBER', 'COLLABORATOR']);

// stripComments removes the HTML comments, which hold the hints of the
// pull request template. A comment that never closes hides the rest of the
// description on GitHub, so it hides the rest here too.
function stripComments(body) {
  return (body || '').replace(/<!--[\s\S]*?(?:-->|$)/g, '');
}

// linkedIssues returns the numbers of the issues of this repository that
// the description links with a closing keyword, in order of appearance.
function linkedIssues(body, owner, repo) {
  const slug = escapeRegExp(`${owner}/${repo}`);
  const re = new RegExp(
    String.raw`\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\b[ \t]*:?[ \t]*` +
      String.raw`(?:#|${slug}#|https://github\.com/${slug}/issues/)(\d+)\b`,
    'gi',
  );
  const numbers = [];
  for (const m of stripComments(body).matchAll(re)) {
    const n = Number.parseInt(m[1], 10);
    if (n > 0 && !numbers.includes(n)) {
      numbers.push(n);
    }
  }
  return numbers;
}

function escapeRegExp(s) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

// field returns the value of a "Name: value" line of the description, or
// null when no such line exists. A list marker and emphasis around the
// name are allowed, as in "- **AI model:** value".
function field(text, name) {
  const re = new RegExp(String.raw`^[ \t]*(?:[-*+][ \t]+)?[*_]*${name}[*_]*[ \t]*:[*_]*(.*)$`, 'im');
  const m = text.match(re);
  if (!m) {
    return null;
  }
  return m[1].replace(/[`*_]/g, '').trim();
}

// aiDisclosure returns the problems of the AI disclosure in the
// description: no problem when the model is "none", or when both the model
// and the reasoning level have a value.
function aiDisclosure(body) {
  const text = stripComments(body);
  const model = field(text, 'AI model');
  if (model === null) {
    return ['The description has no `AI model:` line. Keep the "AI disclosure" section of the pull request template.'];
  }
  if (model === '') {
    return ['The `AI model:` line is empty. Name every model that wrote or reviewed a part of this pull request, or write `none`.'];
  }
  if (/^none\.?$/i.test(model)) {
    return [];
  }
  const level = field(text, 'Reasoning level');
  if (!level) {
    return [
      'The `Reasoning level:` line is missing or empty. Give the reasoning or effort setting of the model, `default` for an unchanged setting, or `not applicable` for a tool without one.',
    ];
  }
  return [];
}

// issueProblems looks up every linked issue and returns the reasons why
// the links do not satisfy the rule.
async function issueProblems(github, owner, repo, numbers) {
  if (numbers.length === 0) {
    return [
      `The description links no issue. Link the issue that this pull request resolves with a closing keyword, for example \`Fixes #123\`. The issue must be open and have the \`${READY_LABEL}\` label.`,
    ];
  }
  const problems = [];
  for (const number of numbers) {
    let issue;
    try {
      ({ data: issue } = await github.rest.issues.get({ owner, repo, issue_number: number }));
    } catch (err) {
      if (err.status !== 404 && err.status !== 410) {
        throw err;
      }
      problems.push(`#${number} is not an issue of this repository.`);
      continue;
    }
    if (issue.pull_request) {
      problems.push(`#${number} is a pull request. Link an issue.`);
    } else if (issue.state !== 'open') {
      problems.push(`Issue #${number} is closed.`);
    } else if (!issue.labels.some((l) => (typeof l === 'string' ? l : l.name) === READY_LABEL)) {
      problems.push(
        `Issue #${number} does not have the \`${READY_LABEL}\` label, so it does not accept pull requests. To work on it, ask in the issue first.`,
      );
    }
  }
  return problems;
}

function closedComment(problems, guide) {
  return [
    MARKER_CLOSED,
    'Thank you for the pull request. An automated check closed it because it does not follow the [contribution rules](' + guide + '):',
    '',
    ...problems.map((p) => `- ${p}`),
    '',
    'To correct a problem in the description, edit the description of this pull request. The check runs again after each edit and reopens the pull request when it passes. Do not open a new pull request for the same change.',
  ].join('\n');
}

function passedComment(note) {
  return [MARKER_PASSED, `The description now follows the contribution rules. ${note}`].join('\n');
}

// run evaluates one pull request and acts on the result. With dryRun it
// only reports what it would do.
async function run({ github, context, core, pr, action, bodyChanged, dryRun }) {
  const { owner, repo } = context.repo;
  const number = pr.number;
  const result = (verdict, detail) => {
    core.info(`#${number}: ${verdict}${detail ? `: ${detail}` : ''}`);
    return { verdict, problems: [] };
  };

  if (pr.merged) {
    return result('skipped', 'merged');
  }
  if (EXEMPT_ASSOCIATIONS.has(pr.author_association)) {
    return result('skipped', `author is ${pr.author_association}`);
  }
  if ((pr.labels || []).some((l) => l.name === SKIP_LABEL)) {
    return result('skipped', `label ${SKIP_LABEL}`);
  }
  if (action === 'edited' && !bodyChanged) {
    return result('skipped', 'the description did not change');
  }

  const comments = await github.paginate(github.rest.issues.listComments, { owner, repo, issue_number: number, per_page: 100 });
  const mine = comments.filter((c) => c.user && c.user.login === BOT_LOGIN && /^<!-- pr-gate: \w+ -->/.test(c.body || ''));
  const last = mine[mine.length - 1];
  const closedByGate = Boolean(last) && last.body.startsWith(MARKER_CLOSED);
  // A person closed this pull request, so the gate leaves it alone.
  if (pr.state === 'closed' && !closedByGate && !dryRun) {
    return result('skipped', 'closed by a person');
  }

  const problems = [
    ...(await issueProblems(github, owner, repo, linkedIssues(pr.body, owner, repo))),
    ...aiDisclosure(pr.body),
  ];
  const guide = `https://github.com/${owner}/${repo}/blob/${pr.base.repo.default_branch}/CONTRIBUTING.md`;

  if (problems.length > 0) {
    core.info(`#${number}: failed\n${problems.map((p) => `  - ${p}`).join('\n')}`);
    if (dryRun) {
      return { verdict: 'failed', problems };
    }
    const body = closedComment(problems, guide);
    if (closedByGate) {
      await github.rest.issues.updateComment({ owner, repo, comment_id: last.id, body });
    } else {
      await github.rest.issues.createComment({ owner, repo, issue_number: number, body });
    }
    if (pr.state === 'open') {
      await github.rest.pulls.update({ owner, repo, pull_number: number, state: 'closed' });
    }
    return { verdict: 'failed', problems };
  }

  core.info(`#${number}: passed`);
  if (dryRun || !closedByGate) {
    return { verdict: 'passed', problems };
  }
  let note = 'The pull request is open again.';
  if (pr.state === 'closed') {
    try {
      await github.rest.pulls.update({ owner, repo, pull_number: number, state: 'open' });
    } catch (err) {
      note = `The check could not reopen the pull request (${err.message}). Open a new pull request from the same branch.`;
    }
  }
  await github.rest.issues.updateComment({ owner, repo, comment_id: last.id, body: passedComment(note) });
  return { verdict: 'passed', problems };
}

// main is the entry point of the workflow. A pull_request_target event
// acts on its pull request. A manual run takes the number of a pull
// request and reports the verdict without a comment and without a close.
async function main({ github, context, core }) {
  if (context.eventName === 'workflow_dispatch') {
    const { owner, repo } = context.repo;
    const pull_number = Number.parseInt(context.payload.inputs.pr, 10);
    const { data: pr } = await github.rest.pulls.get({ owner, repo, pull_number });
    const { verdict, problems } = await run({ github, context, core, pr, action: 'dry-run', bodyChanged: true, dryRun: true });
    await core.summary
      .addHeading(`pr-gate dry run for #${pull_number}: ${verdict}`, 3)
      .addList(problems.length > 0 ? problems : ['No problem found, or the gate does not apply.'])
      .write();
    return;
  }
  // Runs for one pull request queue up, so the state, the description and
  // the labels in the event can be stale when this run starts: an earlier
  // run may have closed the pull request. Read them again.
  const { pull_request: event, action, changes } = context.payload;
  const { owner, repo } = context.repo;
  const { data: pr } = await github.rest.pulls.get({ owner, repo, pull_number: event.number });
  await run({ github, context, core, pr, action, bodyChanged: Boolean(changes && changes.body), dryRun: false });
}

module.exports = main;
Object.assign(module.exports, { stripComments, linkedIssues, aiDisclosure, issueProblems, run, MARKER_CLOSED, MARKER_PASSED });
