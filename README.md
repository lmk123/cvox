# cvox

> [!IMPORTANT]
> **This repository is archived.** cvox is now a Claude Code plugin, maintained in [lmk123/cc-plugins](https://github.com/lmk123/cc-plugins) under [`plugins/cvox`](https://github.com/lmk123/cc-plugins/tree/main/plugins/cvox). Its runtime lives in [lmk123/cvox-core](https://github.com/lmk123/cvox-core). This CLI gets no further updates.

## Install the plugin

```bash
claude plugin marketplace add https://github.com/lmk123/cc-plugins.git
claude plugin install cvox@lmk123
```

Start a new session afterwards. See the [plugin README](https://github.com/lmk123/cc-plugins/tree/main/plugins/cvox) for install scopes, options and the project name setting.

## Migrating from the cvox CLI

Remove the old CLI first. Its hooks live in `~/.claude/settings.json`, and leaving them there next to the plugin makes every alert play twice.

```bash
# Remove cvox hooks from ~/.claude/settings.json and delete ~/.cvox.json
cvox remove --global
```

Then uninstall the binary the way you installed it:

```bash
brew uninstall lmk123/tap/cvox   # Homebrew
npm uninstall -g cvox            # npm
```

If you used `install.sh`, delete the binary it installed (`~/.local/bin/cvox` or `/usr/local/bin/cvox`).

Project `.cvox.json` files are no longer read. To keep a custom project name, run `/cvox:name <name>` in that project; it writes `.cvox.yml`.

## Old documentation

The README for the last CLI release is at [v3.2.0](https://github.com/lmk123/cvox/blob/v3.2.0/README.md).
