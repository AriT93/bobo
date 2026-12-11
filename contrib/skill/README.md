# bobo agent skill

This skill teaches coding agents such as Claude Code and Codex to use bobo for
reading web pages and documents. The agent needs a shell with `bobo` on `PATH`
and Chrome or Chromium installed. PDFs need Poppler, and man pages need mandoc
or groff.

## Install

For Claude Code, copy `bobo/` to `~/.claude/skills/bobo/`, or to
`.claude/skills/bobo/` in a project.

For Codex, copy `bobo/` to `~/.agents/skills/bobo/`, or to
`.agents/skills/bobo/` in a project. Codex discovers skills in those
locations.

From the repository root, these commands symlink the skill for your user, so
it follows the checkout:

```sh
mkdir -p ~/.claude/skills && ln -s "$PWD/contrib/skill/bobo" ~/.claude/skills/bobo
mkdir -p ~/.agents/skills && ln -s "$PWD/contrib/skill/bobo" ~/.agents/skills/bobo
```
