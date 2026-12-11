# bobo agent skill

This portable skill teaches Claude Code, claude.ai and Codex to use bobo for
reading web pages and documents. The skill needs `bobo` on `PATH`; see
[SKILL.md](bobo/SKILL.md) for browser and optional PDF/man-page requirements.

## Install

For Claude Code, copy `bobo/` to `~/.claude/skills/bobo/`, or to
`.claude/skills/bobo/` in a project. For claude.ai, upload the `bobo/`
directory as a skill.

For Codex, copy `bobo/` to `~/.agents/skills/bobo/`, or to
`.agents/skills/bobo/` in a project. Codex discovers skills in those
locations.

From the repository root, this one-line command symlinks the skill for your
user Codex installation:

```sh
mkdir -p ~/.agents/skills && ln -s "$PWD/contrib/skill/bobo" ~/.agents/skills/bobo
```
