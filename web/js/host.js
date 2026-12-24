// What the page around the renderer provides. Everything has a default, so the
// modules work without a call to configure; one before the first render is enough.
//
//   configure({
//     T(msg, ...args) → the text in the reader's language; msg is English, %s and %d take args in order
//     issueHref(key) → where an issue opens in this app, used with onKey ('' links to Jira)
//     issueCard(key) → {Summary, Status, Done, InProgress, Assignee, AvatarURL}, or a Promise of it; null for none.
//       Asked for every pill drawn: the page keeps them, as it knows when one changes
//     avatar(name, url, size) → element
//     highlight(lang, code) → Promise of [[from, to, class], …], offsets in code
//   })
import { h } from './dom.js';

const fill = (f, args) => { let i = 0; return f.replace(/%[sd%]/g, m => (m === '%%' ? '%' : String(args[i++]))); };
const initials = n => n.split(/\s+/).slice(0, 2).map(w => w[0] || '').join('').toUpperCase();
const hue = s => { let n = 0; for (let i = 0; i < s.length; i++) n = (n * 31 + s.charCodeAt(i)) % 360; return n; };

export const host = {
  T: (msg, ...args) => (args.length ? fill(msg, args) : msg),
  issueHref: () => '',
  issueCard: () => null,
  avatar: (name, url, size = 20) => h('span.avatar', { title: name, style: { width: size + 'px', height: size + 'px', fontSize: Math.round(size * 0.42) + 'px', background: `hsl(${hue(name)} 45% 42%)` } },
    initials(name), url && h('img', { src: url, alt: '', loading: 'lazy', onerror: e => e.target.remove() })),
  highlight: () => Promise.resolve([]),
};

export function configure(o) { for (const k in o) if (o[k]) host[k] = o[k]; }

export const T = (msg, ...args) => host.T(msg, ...args);
