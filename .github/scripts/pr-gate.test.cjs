// SPDX-FileCopyrightText: 2026 Yoshi Yamaguchi <ymotongpoo@gmail.com>
// SPDX-License-Identifier: Apache-2.0

// Run with: node --test .github/scripts/pr-gate.test.cjs
'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { test } = require('node:test');

const gate = require('./pr-gate.cjs');

const template = fs.readFileSync(path.join(__dirname, '..', 'PULL_REQUEST_TEMPLATE.md'), 'utf8');

// filled returns the template as a contributor fills it in.
function filled({ issue = 'Fixes #7', model = 'none', level = '' } = {}) {
  return template
    .replace(/^Fixes #$/m, issue)
    .replace(/^- AI model:$/m, `- AI model: ${model}`)
    .replace(/^- Reasoning level:$/m, `- Reasoning level: ${level}`);
}

// The description of pull request #31, shortened: it links an issue with
// a closing keyword and says nothing about AI.
const pr31 = 'Fixes #27\n\n## Root Cause\nIn `t.go`, `endSpan()` dropped every leaf span.\n\n## Summary\n- Added a `keep bool` field.\n';

test('linkedIssues reads closing keywords and ignores everything else', () => {
  const links = (body) => gate.linkedIssues(body, 'ymotongpoo', 'pbt');
  assert.deepEqual(links('Fixes #27'), [27]);
  assert.deepEqual(links('closes: #3, and Resolved #4\r\nfixed #3'), [3, 4]);
  assert.deepEqual(links('Fix ymotongpoo/pbt#9 and close https://github.com/ymotongpoo/pbt/issues/10'), [9, 10]);
  assert.deepEqual(links('Refs #5, see #6, prefixes #7, Fixes other/repo#8'), []);
  assert.deepEqual(links('<!-- Fixes #123 -->\nFixes #'), []);
  assert.deepEqual(links('text <!-- never closed\nFixes #2'), []);
  assert.deepEqual(links(null), []);
});

test('the untouched template links no issue and declares nothing', () => {
  assert.deepEqual(gate.linkedIssues(template, 'ymotongpoo', 'pbt'), []);
  assert.equal(gate.aiDisclosure(template).length, 1);
  assert.match(gate.aiDisclosure(template)[0], /`AI model:` line is empty/);
});

test('aiDisclosure accepts none, or a model with a reasoning level', () => {
  assert.deepEqual(gate.aiDisclosure(filled({ model: 'none' })), []);
  assert.deepEqual(gate.aiDisclosure(filled({ model: 'None.' })), []);
  assert.deepEqual(gate.aiDisclosure(filled({ model: 'claude-fable-5-2', level: 'high' })), []);
  assert.deepEqual(gate.aiDisclosure('**AI model:** `gpt-6.2-sol`\r\n**Reasoning level:** default\r\n'), []);
  assert.match(gate.aiDisclosure(filled({ model: 'claude-fable-5-2' }))[0], /Reasoning level/);
  assert.match(gate.aiDisclosure(pr31)[0], /no `AI model:` line/);
  assert.match(gate.aiDisclosure('<!-- AI model: none -->')[0], /no `AI model:` line/);
});

// fake returns a stand-in for the GitHub client that serves the given
// issues and comments and records every write.
function fake({ issues = {}, comments = [], current = null } = {}) {
  const calls = [];
  const record = (name) => async (args) => {
    calls.push([name, args]);
    return { data: {} };
  };
  const github = {
    paginate: async () => comments,
    rest: {
      issues: {
        listComments: {},
        get: async ({ issue_number }) => {
          if (!issues[issue_number]) {
            throw Object.assign(new Error('Not Found'), { status: 404 });
          }
          return { data: issues[issue_number] };
        },
        createComment: record('createComment'),
        updateComment: record('updateComment'),
      },
      pulls: { update: record('pulls.update'), get: async () => ({ data: current }) },
    },
  };
  return { github, calls };
}

const context = { repo: { owner: 'ymotongpoo', repo: 'pbt' } };
const core = { info: () => {} };
const ready = { state: 'open', labels: [{ name: 'bug' }, { name: 'pr-ready' }] };

function pull(overrides = {}) {
  return {
    number: 40,
    state: 'open',
    merged: false,
    author_association: 'NONE',
    labels: [],
    body: filled(),
    base: { repo: { default_branch: 'main' } },
    ...overrides,
  };
}

async function gateRun(github, pr, extra = {}) {
  return gate.run({ github, context, core, pr, action: 'opened', bodyChanged: false, dryRun: false, ...extra });
}

test('a pull request that follows the rules passes without a comment', async () => {
  const { github, calls } = fake({ issues: { 7: ready } });
  const { verdict } = await gateRun(github, pull());
  assert.equal(verdict, 'passed');
  assert.deepEqual(calls, []);
});

test('the description of #31 gets one comment with both problems and a close', async () => {
  const { github, calls } = fake({ issues: { 27: { state: 'open', labels: [{ name: 'bug' }] } } });
  const { verdict, problems } = await gateRun(github, pull({ body: pr31 }));
  assert.equal(verdict, 'failed');
  assert.equal(problems.length, 2);
  assert.match(problems[0], /Issue #27 does not have the `pr-ready` label/);
  assert.match(problems[1], /no `AI model:` line/);
  assert.deepEqual(calls.map((c) => c[0]), ['createComment', 'pulls.update']);
  assert.ok(calls[0][1].body.startsWith(gate.MARKER_CLOSED));
  assert.match(calls[0][1].body, /blob\/main\/CONTRIBUTING\.md/);
  assert.equal(calls[1][1].state, 'closed');
});

test('each kind of bad link is a problem', async () => {
  const cases = [
    ['Fixes #1', /#1 is not an issue of this repository/],
    ['Fixes #2', /Issue #2 is closed/],
    ['Fixes #3', /#3 is a pull request/],
    ['Fixes #7 and fixes #4', /Issue #4 does not have the `pr-ready` label/],
    ['Refs #7', /links no issue/],
  ];
  const issues = {
    2: { state: 'closed', labels: [{ name: 'pr-ready' }] },
    3: { state: 'open', labels: [{ name: 'pr-ready' }], pull_request: {} },
    4: { state: 'open', labels: [] },
    7: ready,
  };
  for (const [issue, want] of cases) {
    const { github } = fake({ issues });
    const { problems } = await gateRun(github, pull({ body: filled({ issue }) }));
    assert.equal(problems.length, 1, issue);
    assert.match(problems[0], want);
  }
});

test('the gate does not apply to maintainers, the skip label, merged pull requests and title edits', async () => {
  const bad = { body: pr31 };
  const skipped = [
    [pull({ ...bad, author_association: 'OWNER' }), {}],
    [pull({ ...bad, author_association: 'COLLABORATOR' }), {}],
    [pull({ ...bad, labels: [{ name: 'skip-pr-gate' }] }), { action: 'reopened' }],
    [pull({ ...bad, merged: true, state: 'closed' }), {}],
    [pull(bad), { action: 'edited', bodyChanged: false }],
  ];
  for (const [pr, extra] of skipped) {
    const { github, calls } = fake();
    const { verdict } = await gateRun(github, pr, extra);
    assert.equal(verdict, 'skipped');
    assert.deepEqual(calls, []);
  }
});

test('an edit that corrects the description reopens a pull request that the gate closed', async () => {
  const closed = { id: 5, user: { login: 'github-actions[bot]' }, body: `${gate.MARKER_CLOSED}\n...` };
  const { github, calls } = fake({ issues: { 7: ready }, comments: [closed] });
  const pr = pull({ state: 'closed', body: filled({ model: 'claude-fable-5-2', level: 'high' }) });
  const { verdict } = await gateRun(github, pr, { action: 'edited', bodyChanged: true });
  assert.equal(verdict, 'passed');
  assert.deepEqual(calls.map((c) => c[0]), ['pulls.update', 'updateComment']);
  assert.equal(calls[0][1].state, 'open');
  assert.ok(calls[1][1].body.startsWith(gate.MARKER_PASSED));
});

test('an edit that still fails updates the comment and does not add another', async () => {
  const closed = { id: 5, user: { login: 'github-actions[bot]' }, body: `${gate.MARKER_CLOSED}\n...` };
  const { github, calls } = fake({ issues: { 7: ready }, comments: [closed] });
  const pr = pull({ state: 'closed', body: filled({ model: 'claude-fable-5-2' }) });
  await gateRun(github, pr, { action: 'edited', bodyChanged: true });
  assert.deepEqual(calls.map((c) => c[0]), ['updateComment']);
});

test('the gate leaves alone a pull request that a person closed', async () => {
  const spoofed = { id: 6, user: { login: 'someone' }, body: `${gate.MARKER_CLOSED}\n...` };
  const passed = { id: 7, user: { login: 'github-actions[bot]' }, body: `${gate.MARKER_PASSED}\n...` };
  for (const comments of [[], [spoofed], [passed]]) {
    const { github, calls } = fake({ issues: { 7: ready }, comments });
    const { verdict } = await gateRun(github, pull({ state: 'closed' }), { action: 'edited', bodyChanged: true });
    assert.equal(verdict, 'skipped');
    assert.deepEqual(calls, []);
  }
});

test('a dry run reports the verdict and writes nothing', async () => {
  const { github, calls } = fake({ issues: { 27: { state: 'closed', labels: [] } } });
  const { verdict, problems } = await gateRun(github, pull({ state: 'closed', body: pr31 }), { dryRun: true });
  assert.equal(verdict, 'failed');
  assert.equal(problems.length, 2);
  assert.deepEqual(calls, []);
});

// The author opens a pull request with the empty template and fills it in
// a moment later. The run for the edit starts after the run for the open
// closed the pull request, and its event still says that it is open.
test('a run for an event acts on the current pull request, not on the one in the event', async () => {
  const closed = { id: 5, user: { login: 'github-actions[bot]' }, body: `${gate.MARKER_CLOSED}\n...` };
  const { github, calls } = fake({ issues: { 7: ready }, comments: [closed], current: pull({ state: 'closed' }) });
  const payload = { action: 'edited', changes: { body: { from: '' } }, pull_request: pull({ state: 'open' }) };
  await gate({ github, context: { ...context, eventName: 'pull_request_target', payload }, core });
  assert.deepEqual(calls.map((c) => c[0]), ['pulls.update', 'updateComment']);
  assert.equal(calls[0][1].state, 'open');
});
