// A link to an issue on this Jira site, drawn as a pill: [status] KEY summary (avatar).
// The card in it is the page's (host.js issueCard).
import { h } from './dom.js';
import { host } from './host.js';

// jiraKey is the issue key href points at on the site at base (…/browse/ABC-1,
// or a board's …?selectedIssue=ABC-1), '' when it is not one.
export function jiraKey(href, base) {
  base = String(base || '').replace(/\/+$/, '');
  if (!base || !String(href).toLowerCase().startsWith(base.toLowerCase() + '/')) return '';
  const m = /\/browse\/([A-Za-z][A-Za-z0-9_]*-\d+)(?=$|[/?#])/.exec(href) || /[?&]selectedIssue=([A-Za-z][A-Za-z0-9_]*-\d+)(?=$|[&#])/.exec(href);
  return m ? m[1].toUpperCase() : '';
}

const catOf = c => (c.Done ? 'done' : c.InProgress ? 'indeterminate' : 'new');

// issuePill draws key at once and fills in the rest when its card comes. A click calls onKey;
// without onKey it opens url in a new tab.
export function issuePill(key, onKey, url) {
  const here = onKey && host.issueHref(key);
  const sum = h('span.ip-sum'), a = h('a.issue-pill', { href: here || url || '#', target: here ? null : '_blank', rel: here ? null : 'noopener', title: url || key,
    onclick: e => { if (!onKey || e.metaKey || e.ctrlKey) return; e.preventDefault(); onKey(key); } },
  h('span.ip-key', key));
  Promise.resolve().then(() => host.issueCard(key)).catch(() => null).then(c => {
    if (!c) return a.classList.add('missing');
    sum.textContent = c.Summary || '';
    a.title = key + ' ' + (c.Summary || '') + (c.Assignee ? ' · ' + c.Assignee : '');
    if (c.Status) a.prepend(h('span.pill.cat-' + catOf(c), c.Status));
    a.append(sum);
    if (c.Assignee) a.append(host.avatar(c.Assignee, c.AvatarURL, 16));
  });
  return a;
}
