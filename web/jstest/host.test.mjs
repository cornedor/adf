import test from 'node:test';
import assert from 'node:assert/strict';
import { host, configure, T } from '../js/host.js';
import { jiraKey } from '../js/issuepill.js';
import { spans, cached } from '../js/codehl.js';

test('T fills in its arguments until the page translates', () => {
  assert.equal(T('Panel: %s', 'Info'), 'Panel: Info');
  assert.equal(T('100% %d', 3), '100% 3');
  assert.equal(T('100%'), '100%');
  configure({ T: (msg, ...args) => 'nl:' + msg + args.join() });
  assert.equal(T('Panel: %s', 'Info'), 'nl:Panel: %sInfo');
});

test('configure keeps the default of what it is not given', () => {
  const card = host.issueCard;
  configure({ issueCard: undefined, issueHref: key => '/issue/' + key });
  assert.equal(host.issueCard, card);
  assert.equal(host.issueHref('AB-1'), '/issue/AB-1');
});

test('code is highlighted once, and a highlighter that fails colours nothing', async () => {
  let calls = 0;
  configure({ highlight: async () => { calls++; return [[0, 3, 'k']]; } });
  assert.deepEqual(await Promise.all([spans('go', 'var a'), spans('Go', 'var a')]), [[[0, 3, 'k']], [[0, 3, 'k']]]);
  assert.equal(calls, 1);
  assert.deepEqual(cached('go', 'var a'), [[0, 3, 'k']]);
  configure({ highlight: () => { throw new Error('no'); } });
  assert.deepEqual(await spans('go', 'var b'), []);
});

test('jiraKey reads a key off a link to this site only', () => {
  const site = 'https://example.atlassian.net/';
  assert.equal(jiraKey('https://example.atlassian.net/browse/ab-12?x=1', site), 'AB-12');
  assert.equal(jiraKey('https://example.atlassian.net/jira/boards/1?selectedIssue=AB-12', site), 'AB-12');
  assert.equal(jiraKey('https://other.atlassian.net/browse/AB-12', site), '');
});
