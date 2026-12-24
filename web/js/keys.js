// Shortcuts as this platform writes them.
const MAC = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || '');
// A hint text's ctrl+ as this platform presses it: modText('Bold (ctrl+b)').
export const modText = s => (MAC ? s.replace(/ctrl\+/g, '⌘') : s);
// kbd('mod+alt+1') → ⌃⌥1, or ⌘⌥1 on a mac.
export const kbd = spec => spec.replace(/\bmod\+/g, MAC ? '⌘' : '⌃').replace('ctrl+', '⌃').replace('alt+', '⌥').replace('meta+', '⌘');
