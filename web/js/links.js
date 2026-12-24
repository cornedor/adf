// The web addresses in a text, [from, to] each, less what belongs to the sentence around one: marks at its end, and a
// closing bracket it did not open. text.go does the same.
export function bareURLs(text) {
  const out = [];
  for (const m of text.matchAll(/\bhttps?:\/\/[^\s\p{Z}<>"]+/gu)) {
    const u = m[0].split('](')[0], extra = {};
    for (const [open, close] of ['()', '[]', '{}']) extra[close] = u.split(close).length - u.split(open).length;
    let n = u.length;
    while (n && (extra[u[n - 1]] > 0 ? extra[u[n - 1]]-- : '.,;:!?\'*_`”’…'.includes(u[n - 1]))) n--;
    if (!/^https?:\/*$/.test(u.slice(0, n))) out.push([m.index, m.index + n]);
  }
  return out;
}
