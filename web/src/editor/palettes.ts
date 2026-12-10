// Color schemes, shared by the editor theme (themes.ts, lazy) and the app
// chrome (main bundle). No CodeMirror imports here.

export interface Palette {
  dark: boolean;
  bg: string; fg: string; panel: string; gutter: string; selection: string; cursor: string; line: string;
  comment: string; keyword: string; string: string; number: string; func: string; type: string; variable: string; punct: string;
}

// Approximations of popular editor color schemes. Tweak freely.
export const palettes: Record<string, Palette> = {
  "Tokyo Night": { dark: true, bg: "#1a1b26", fg: "#c0caf5", panel: "#16161e", gutter: "#3b4261", selection: "#283457", cursor: "#c0caf5", line: "#1f2335",
    comment: "#565f89", keyword: "#bb9af7", string: "#9ece6a", number: "#ff9e64", func: "#7aa2f7", type: "#2ac3de", variable: "#c0caf5", punct: "#89ddff" },
  "Gruvbox Dark": { dark: true, bg: "#282828", fg: "#ebdbb2", panel: "#1d2021", gutter: "#665c54", selection: "#504945", cursor: "#ebdbb2", line: "#32302f",
    comment: "#928374", keyword: "#fb4934", string: "#b8bb26", number: "#d3869b", func: "#8ec07c", type: "#fabd2f", variable: "#83a598", punct: "#fe8019" },
  "Catppuccin Mocha": { dark: true, bg: "#1e1e2e", fg: "#cdd6f4", panel: "#181825", gutter: "#585b70", selection: "#45475a", cursor: "#f5e0dc", line: "#262637",
    comment: "#6c7086", keyword: "#cba6f7", string: "#a6e3a1", number: "#fab387", func: "#89b4fa", type: "#f9e2af", variable: "#cdd6f4", punct: "#94e2d5" },
  "One Dark": { dark: true, bg: "#282c34", fg: "#abb2bf", panel: "#21252b", gutter: "#4b5263", selection: "#3e4451", cursor: "#528bff", line: "#2c313c",
    comment: "#5c6370", keyword: "#c678dd", string: "#98c379", number: "#d19a66", func: "#61afef", type: "#e5c07b", variable: "#e06c75", punct: "#56b6c2" },
  "Solarized Light": { dark: false, bg: "#fdf6e3", fg: "#586e75", panel: "#eee8d5", gutter: "#93a1a1", selection: "#e3dcc6", cursor: "#657b83", line: "#f5efdc",
    comment: "#93a1a1", keyword: "#859900", string: "#2aa198", number: "#d33682", func: "#268bd2", type: "#b58900", variable: "#586e75", punct: "#cb4b16" },
};

/** CSS variables for the app chrome, so the whole UI follows the editor theme. */
export function chromeVars(name: string): Record<string, string> {
  const p = palettes[name] ?? palettes["Tokyo Night"];
  return { "--bg": p.bg, "--fg": p.fg, "--panel": p.panel, "--muted": p.comment, "--accent": p.func, "--border": p.gutter, "--error": p.number };
}
