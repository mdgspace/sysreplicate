# AGENTS.md

Instructions for AI coding agents (and the humans working with them) on SysReplicate. Read all of it before changing anything.

> **Last verified against the code:** 2026-12-24, commit `209ac7c` on `main`.
> If anything below no longer matches the code, fixing this file is part of your change. See [§6.1](#61-keep-this-file-current-mandatory).

## Contents

- [1. What this project is](#1-what-this-project-is)
- [2. Read before you start](#2-read-before-you-start)
- [3. Commands](#3-commands)
- [4. Architecture](#4-architecture)
- [5. Intentional behaviour vs known bugs](#5-intentional-behaviour-vs-known-bugs)
- [6. Rules for every change](#6-rules-for-every-change)
- [7. Pull request checklist](#7-pull-request-checklist)

---

## 1. What this project is

SysReplicate is a Linux-only Go program for people who reinstall or switch distributions. On the old system it packs SSH/GPG keys, a fixed list of dotfiles, the installed package list, custom systemd units (`.service`, `.timer` and `.target` only) and cron files (the user's crontab and system cron) into one tarball. On the new system it writes keys and dotfiles back and generates a shell script that reinstalls packages and is meant to restore the automation files (that part is broken today; see §5).

The long-term goal is to be the only tool anyone needs to hop distros. The full plan, with a stable ID for every feature (such as `TR-03`), is in [`docs/vision/VISION.md`](docs/vision/VISION.md). Today's user-facing behaviour is described in the [README](README.md).

## 2. Read before you start

1. **This file.** Architecture and rules.
2. **`docs/context/<feature>.md`** for every feature your change touches. These explain why the code is the way it is, which limitations are deliberate, and what is intentionally left for later. If no context file exists for a feature, say so in your PR.
3. **`docs/vision/VISION.md`** to see where the feature is heading and which phase it belongs to.
4. **`README.md`** for user-facing behaviour.

Do not "fix" something listed under *Intentional limitations* or *Left for later* in a context file, or under "Intentional" in [§5](#5-intentional-behaviour-vs-known-bugs) here, unless your task is to change it. If you think one of those is actually a bug, raise it in the PR description instead of changing it quietly.

## 3. Commands

| Task | Command |
|---|---|
| Build | `go build -o dist/sysreplicate ./cmd/sysreplicate` |
| Run | `go run ./cmd/sysreplicate` (Linux only; opens a terminal menu) |
| Vet | `go vet ./...` |
| Format changed files | `gofmt -w <files you changed>` |
| Tests | `go test -race ./...` runs unit and integration tests; add `-short` for unit tests only. See [§6.5](#65-tests-mandatory-when-relevant) |
| Lint, as CI does | `golangci-lint run --new-from-merge-base=origin/main` (golangci-lint v2.16.0, config in `.golangci.yml`) |
| Vulnerability scan | `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...` |

- Go version: `go.mod` declares `go 1.26.0` as the minimum, because `golang.org/x/crypto`, `x/sys` and `x/text` require it. Only Go 1.26 and 1.27 get upstream fixes, so build releases with a current Go.
- Generated files (tarballs, scripts, package JSON) go to `dist/` relative to the current directory. `dist/` is gitignored; never commit it. Build the binary into `dist/` too: a binary at the repo root is not ignored and can be committed by accident.
- Restore writes outside `dist/`: dotfiles go into `$HOME`, and keys go to the absolute paths recorded at backup time.
- Running a backup reads your real `~/.ssh` and `~/.gnupg`, and running a restore overwrites files in your home folder. Test risky changes in a VM or container, not on your own system.
- Every Go file is gofmt-formatted, and CI fails if any tracked Go file isn't. Run `gofmt -w` on the files you change; `gofmt -l $(git ls-files '*.go')` lists anything CI would flag. Group imports the way `goimports` does: standard library first, then a blank line, then module imports.
- CI fails if `go.mod` or `go.sum` is not tidy. Run `go mod tidy` after adding or removing imports.

**CI** (`.github/`)

| Workflow and job | Runs on | Checks |
|---|---|---|
| `workflows/ci.yml`, Test | Pull requests, pushes to `main` | `go mod tidy -diff`, `go mod verify`, build (amd64 and arm64), vet, then unit tests (`-short`) and integration tests (`-run '^TestIntegration'`) as separate steps, both with `-race -shuffle=on`. Runs twice: on the exact `go.mod` version and on the latest stable Go |
| `workflows/ci.yml`, Lint | Pull requests, pushes to `main` | gofmt on every tracked Go file; golangci-lint v2.16.0 (on Go 1.27.x) on changed lines only |
| `workflows/govulncheck.yml` | Pull requests, pushes to `main`, weekly, manual | govulncheck v1.11.0 with the latest stable Go |
| `dependabot.yml` | Monthly, 7-day cooldown | One grouped PR for GitHub Actions, one for Go modules |

Decisions in the CI setup that are deliberate, not gaps:
- golangci-lint looks only at what a change touches, because the existing code has 20 errcheck, 9 gosec, 2 unused and 1 staticcheck findings. Widen it to the whole tree only after cleanup commits make it pass.
- gofmt runs as its own step over every tracked Go file, not as a golangci-lint formatter: in new-issues mode golangci-lint would check formatting only on changed lines, and in testing it missed some of those.
- The lint job pins Go to 1.27.x instead of `stable`, because golangci-lint can't load packages built by a newer Go than the one it was compiled with. Bump that Go version and the golangci-lint `version` together, by hand. Dependabot updates neither, nor the govulncheck version.
- `ci.yml` can't be started by hand. A manual run has no diff, so lint would check the whole tree and fail on old problems. Use "Re-run jobs" instead.
- govulncheck uses the latest Go instead of the `go.mod` minimum, which would report standard library advisories already fixed in newer releases. Advisories it lists as "not called" don't fail the job.
- Actions are pinned to full commit SHAs with a version comment. Keep that form when editing; Dependabot updates them after a 7-day cooldown.
- A new push to a pull request cancels that PR's previous run. Every push to `main` gets its own run.
- golangci-lint judges only changed lines, so a problem a change causes on an untouched line isn't reported. For example, deleting a function's last caller leaves the function `unused` at a line the change didn't touch. Reviewers should watch for this.

## 4. Architecture

### 4.1 Layers

```mermaid
flowchart TD
  main[cmd/sysreplicate] --> ui[internal/ui]
  ui --> tui[internal/tui]
  ui --> backup[internal/core/backup]
  ui --> generator[internal/core/generator]
  ui --> platform[internal/platform]
  backup --> generator
  backup --> automation[internal/core/automation]
  backup --> platform
  generator --> automation
  automation --> util[internal/util]
  backup --> domain[internal/domain]
  generator --> domain
  automation --> domain
  platform --> domain
  ui --> domain
```

| Layer | Package | Job | Rule |
|---|---|---|---|
| Entry | `cmd/sysreplicate` | Calls `ui.Run()` | Nothing else goes here |
| Orchestration | `internal/ui` | Menu wiring, stdin prompts, calling core code | No backup or restore logic of its own |
| Rendering | `internal/tui` | Bubble Tea menu and Lip Gloss styles | No imports from other internal packages |
| Core | `internal/core/backup` | Unified backup, restore, encryption, key and dotfile scanning | May use generator, automation, platform, domain |
| Core | `internal/core/automation` | Detect, pack and generate restore commands for systemd units and cron | May use domain, util |
| Core | `internal/core/generator` | Install scripts, keys-only and dotfiles-only tarballs, package JSON | May use automation, domain |
| Host access | `internal/platform` | Distro detection and package listing (runs host commands) | May use domain only |
| Types | `internal/domain` | Structs, paths, shell command strings, scan lists | No I/O, no imports from other internal packages |
| Helpers | `internal/util` | Levelled logger | No imports from other internal packages |
| Test helpers | `internal/testutil` | Fake home, fake PATH, file and tarball helpers for tests | Imported only by `_test.go` files |

Keep imports pointing downward as in the diagram. Never import `ui` or `tui` from core code.

The table describes the intended layering. Two places in today's code break it; don't copy them:
- `backup.GetCustomPaths` (core, `key.go`) prompts on stdin with its own `bufio.Scanner`. The `ui` functions use a second scanner on the same stdin, so piped input can be lost between them. Keep this in mind when testing with fed-in stdin.
- `ui.RunPackageReplication` writes the menu 3 output files itself (`MkdirAll`, `WriteFile`) instead of leaving that to core code.

### 4.2 Package by package

| Package | File | What it holds |
|---|---|---|
| `cmd/sysreplicate` | `main.go` | `main()` calls `ui.Run()` |
| `internal/ui` | `orchestrator.go` | `Run()`: checks `runtime.GOOS` (Linux only), shows the menu, maps choices 1–5 to functions |
| | `backup_integration.go` | `RunUnifiedBackup`, `RunRestore`, `RunKeysBackup`, `RunDotfileBackup`, `RunPackageReplication`: prompts with `bufio.Scanner` on stdin, then calls core code |
| `internal/tui` | `model.go`, `tea.go` | Bubble Tea `model` and `PublicOptions(list) (int, error)`, which returns the chosen item (1-based; 6 means the user quit) |
| | `components.go`, `styles.go` | `PrintTitle`, `PrintText`, `PrintError` and render helpers |
| `internal/core/backup` | `unified_backup.go` | `UnifiedBackupData` (the archive's JSON) and `UnifiedBackupManager.CreateUnifiedBackup`: detect distro, list packages, encrypt keys, scan dotfiles, detect automation, write the tarball |
| | `restore.go` | `RestoreManager.RestoreFromBackup`: read and hash-check the JSON, decrypt keys to their original paths, extract `dotfiles/` into `$HOME`, generate the install script |
| | `encrypt.go` | `DeriveKey` (Argon2id), `NewKeyDerivationParams`, `EncryptFile` (AES-256-GCM), `HashPayload`, `VerifyHash` |
| | `key.go` | `BackupManager.CreateBackup` (keys-only backup), `processCustomPaths`, `GetCustomPaths` (prompts for extra key paths) |
| | `search.go` | `searchStandardLocations`, `discoverKeyFiles`, `isKeyFile` (matches by file name patterns) |
| | `dotfile_scanner.go` | `ScanDotfiles()`: for each path in `domain.DotfilePaths`, records folders without walking them, reads files, and marks files containing a NUL byte as binary (binary files are left out of the full backup, but the dotfiles-only tarball still includes them) |
| | `dotfiles_backup.go` | `DotfileBackupManager.CreateDotfileBackup` (dotfiles-only tarball) |
| `internal/core/automation` | `automation.go` | `AutomationManager`, `DetectAutomation`, `isCustomSystemDUnit` (symlink check against package dirs), `getSystemDUnitStatus` (stub that always returns false) |
| | `scanner.go` | `detectSystemDUnits` (walks `/etc/systemd/system`, keeps only `.service`, `.timer` and `.target`), `detectCronjobs` |
| | `backup.go` | `BackupAutomation` (writes unit and cron files into the tarball), `ValidateAutomationData` |
| | `restore.go` | `GenerateRestorationCommands`: `cp`, `systemctl enable --now` and `crontab` lines for the install script |
| `internal/core/generator` | `scripts.go` | `GenerateInstallScript(baseDistro, packages, automation, path)` |
| | `archive.go` | `CreateBackupTarball` (keys-only), `CreateDotfilesBackupTarball` |
| | `metadata.go` | `GenerateMetadata` (package JSON for menu option 3) |
| `internal/platform` | `distro.go` | `knownDistros` map, `DetectDistro() (distro, baseDistro)`, `IsImmutableDistro()` |
| | `packages.go` | `FetchPackages(baseDistro)` runs the fetch command for the family, plus Flatpak and Snap |
| `internal/domain` | `constants.go` | Output paths (except the keys-only tarball path, hard-coded in `key.go`), install and fetch command strings per family, `DotfilePaths`, key locations and patterns, package-managed systemd dirs |
| | `metadata.go` | `SystemInfo`, `KeyDerivationParams`, `BackupData`, `EncryptedKey`, `Dotfile`, `BackupMetadata` |
| | `automation.go` | `AutomationData`, `SystemDUnit`, `Cronjob` |
| `internal/util` | `logging.go` | `Logger` with Debug/Info/Warn/Error levels (used by the automation package) |
| `internal/testutil` | `testutil.go` | `FakeHome`, `WorkDir`, `FakePATH`, `Umask`, and helpers to write files with exact modes and read or write `.tar.gz` archives |

### 4.3 Flows

**Menu 1, full backup** (`ui.RunUnifiedBackup`)
1. Prompt for the passphrase twice; warn if `platform.IsImmutableDistro()`.
2. Prompt for extra key paths (`backup.GetCustomPaths`).
3. `CreateUnifiedBackup`: `NewKeyDerivationParams` → `DeriveKey` → `platform.DetectDistro` → `platform.FetchPackages` → `backupKeys` → `backupDotfiles` → `backupAutomation` → `createUnifiedTarball`.
4. Output: `dist/unified-backup-<timestamp>.tar.gz`.

**Menu 2, restore** (`ui.RunRestore`)
1. Prompt for the tarball path, a `y` confirmation and the passphrase.
2. `RestoreFromBackup`: `extractBackupData` (checks `integrity.hash` if present) → `restoreKeys` → `restoreDotfiles` → `generateInstallScript`.
3. Output: keys written to their recorded absolute paths, dotfiles written into `$HOME`, and `dist/restored_packages_install.sh`, which the user runs.

**Menu 3, packages only** (`ui.RunPackageReplication`): `DetectDistro` → `FetchPackages` → `dist/sys-info/package.json` and `dist/setup.sh`.

**Menu 4, keys only** (`ui.RunKeysBackup`): passphrase → `backup.GetCustomPaths` → `BackupManager.CreateBackup` → `dist/key-backup-<timestamp>.tar.gz`. Nothing creates `dist/` on this path, so it fails if `dist/` doesn't exist yet. Menu 2 cannot restore this format.

**Menu 5, dotfiles only** (`ui.RunDotfileBackup`): `CreateDotfileBackup` → `dist/dotfile-backup.tar.gz` (unencrypted, overwritten each time). Menu 2 cannot restore this format.

### 4.4 Data formats

**Full backup tarball** (menu 1)

| Entry | Contents |
|---|---|
| `integrity.hash` | Hex SHA-256 of `unified_backup.json` (unkeyed) |
| `unified_backup.json` | `UnifiedBackupData`: timestamp, system info, encrypted keys, dotfile metadata (including file contents), packages by source, automation data, distro, base distro, key-derivation params |
| `dotfiles/<path relative to $HOME>` | Each non-binary dotfile |
| `automation/systemd/<unit>` | Custom unit files |
| `automation/cron/<file>` | Cron files |

Quirks of `unified_backup.json` that tests and readers must expect:
- `system_info.distro` and `system_info.base_distro` are always empty. The real values are in the top-level `distro` and `base_distro` fields.
- `automation` is `null` when automation validation fails, which happens on any system with an enabled custom unit (see §5).
- `packages` keys come from `FetchPackages`: `official_packages`, `yay_packages` (Arch foreign packages), `flatpak_packages`, `snap_packages`.
  - `flatpak_packages` and `snap_packages` are always present. When the tool isn't installed they hold `[""]`, which also adds 1 each to the printed package total.
  - `official_packages` is missing for unknown families.

**Keys-only tarball** (menu 4): `integrity.hash` plus `backup.json` (`domain.BackupData`: timestamp, system info, encrypted keys, key-derivation params).

**Dotfiles-only tarball** (menu 5): `backup.json` (`domain.BackupMetadata`: timestamp, hostname, files with contents), plus each file at its `$HOME`-relative path, with no `dotfiles/` prefix and no hash.

Changing any of these formats breaks existing archives. Say so in the PR and the feature's context file.

### 4.5 Encryption

- Key derivation: Argon2id, time 3, memory 64 MiB, 4 threads, 32-byte key, 32-byte random salt (`encrypt.go`).
- Each key file is encrypted separately with AES-256-GCM. The nonce is prepended to the ciphertext and the result is base64-encoded into `EncryptedKey.EncryptedData`.
- Only the salt and cost settings are stored. The passphrase and derived key never touch disk.
- Dotfiles, package lists and automation files are **not** encrypted.

### 4.6 Distro families and package managers

`DetectDistro` reads the first readable file of `/etc/os-release`, `/etc/lsb-release` and `/etc/issue`. It only parses `ID=` and `ID_LIKE=` lines, which only os-release has, so in practice detection needs `/etc/os-release`. It tries `ID` and then each `ID_LIKE` entry against `knownDistros` and returns `(distro, baseDistro)`.

- Base distros: `debian`, `arch`, `rhel`, `fedora`, `void`, `opensuse`, `alpine`, `nixos`, `gentoo`, or `unknown`.
- If no file can be read, both values are `unknown`. If a file is read but has no `ID=` line, `distro` is an empty string.

Adding a distro family today means editing four places, which must stay in step:
1. `knownDistros` in `internal/platform/distro.go`
2. The fetch and install command constants in `internal/domain/constants.go`
3. The `switch` in `platform.FetchPackages`
4. The `switch` in `generator.GenerateInstallScript`

VISION.md Phase 1 replaces this with one `PackageManager` implementation per family.

### 4.7 Output, logging and errors

- Core backup and restore code prints progress with `fmt.Println` directly. New code should return results and errors and leave printing to `ui`; don't add more direct printing in core packages.
- The automation package logs through `util.Logger` (`automation.Log`) to stderr.
- Most core errors are wrapped with context (`fmt.Errorf("...: %w", err)`). The generator package mostly returns bare errors.
- Errors from deferred `Close()` calls on files, gzip and tar writers are ignored everywhere, so a truncated archive can be reported as a success.
- Per-item failures (one key, one dotfile) are printed as warnings and skipped rather than aborting the run.
- Go map iteration order is random. `GenerateInstallScript` loops over the packages map, so the order of script sections (official, yay, Flatpak, Snap) changes between runs; `restoreKeys` also loops over a map. Sort keys before asserting on output in tests.

## 5. Intentional behaviour vs known bugs

**Intentional (do not change without a task that says so)**

| Behaviour | Why |
|---|---|
| The binary never runs `sudo`; it writes a script the user runs | Keeps the tool unprivileged; a failed package install can't abort the home-folder restore |
| Restore overwrites existing files after one `y` | Simple first version; per-file conflict handling is VISION `RST-05` |
| Linux only; on other operating systems it prints an error and stops (exit status 0) | Out of scope ([VISION §12](docs/vision/VISION.md#12-non-goals)) |
| Package names are not translated between families | Planned as the translation engine (VISION `TR-02` to `TR-06`) |
| Immutable distros only get a warning, and only in menu 1 | Proper handling is VISION `TR-14` |
| No CLI flags or config file | Subcommands and config are VISION `UI-01` and `UI-05` |

**Known bugs**

These are real defects, not design choices. Fixes are planned in [VISION Phase 0](docs/vision/VISION.md#phase-0-make-what-exists-correct), except proper different-username support (VISION `RST-07`, Phase 3). The list is not exhaustive: if you find a new one, add a row, plus a skipped test where practical (see [§6.5](#65-tests-mandatory-when-relevant)). Most rows already have a skipped test that checks the correct behaviour.

| Bug | Where |
|---|---|
| The install script uses the **source** distro's package manager, not the target's | `internal/core/backup/restore.go`, `generateInstallScript` |
| Package fetch commands are wrong for every family except Arch (versions pinned, wrong columns, wrong `ls`) | `internal/domain/constants.go` |
| `~/.config` is listed but skipped because folders are not walked | `internal/core/backup/dotfile_scanner.go` |
| Enabled custom units appear twice (once more as a `*.wants` symlink) and fail validation, so all automation is dropped | `internal/core/automation/scanner.go`, `backup.go` |
| Automation files are never unpacked on restore, so the script's `sudo cp` lines fail. Because of `set -e`, the script stops at the first one, and cron restoration never runs | `internal/core/backup/restore.go`, `internal/core/automation/restore.go` |
| Unguarded lines (Flatpak, snapd and yay bootstrap, `sudo cp`) also stop the whole script under `set -e` when they fail | `internal/core/generator/scripts.go`, `internal/core/automation/restore.go` |
| The install script always installs Flatpak and snapd when they're missing, even if the old system had neither, because their lists are `[""]` rather than absent. On Arch, `pacman -S snapd` fails (snapd is not in the official repos), which stops the script | `internal/platform/packages.go`, `internal/core/generator/scripts.go` |
| The yay bootstrap runs `pacman -S yay`, but yay is only in the AUR, so it fails on plain Arch | `internal/core/generator/scripts.go` |
| User crontabs are read only from Debian's `/var/spool/cron/crontabs/$USER`, which normally needs root; all of `/etc/crontab` and `/etc/cron.d` is captured, including package-provided files | `internal/domain/constants.go`, `internal/core/automation/scanner.go` |
| The GPG public keyring (`pubring.kbx`, `public-keys.d/pubring.db`) is not matched | `internal/domain/constants.go`, `search.go` |
| A wrong passphrase still overwrites dotfiles and prints "completed successfully"; "Keys restored" shows the number of keys in the archive, not the number restored, and "Dotfiles restored" counts every scanned entry, including `~/.config` and binary files | `internal/core/backup/restore.go` |
| Keys are restored to the old machine's absolute paths (such as `/home/olduser/.ssh/...`), while dotfiles go to the new `$HOME`; a different username breaks key restore | `internal/core/backup/restore.go` |
| `~/.ssh` and `~/.gnupg` are created with mode 0755 on restore | `internal/core/backup/restore.go` |
| Tar entries under `dotfiles/` are not checked for `..`, so a crafted archive can write outside `$HOME`; the unkeyed hash doesn't prevent this | `internal/core/backup/restore.go` |
| The passphrase is echoed while typing | `internal/ui/backup_integration.go` |
| `.npmrc` and shell history are stored in plain text, twice | `internal/domain/constants.go`, `unified_backup.go` |
| Masked units (symlinks to `/dev/null` in `/etc/systemd/system`) are captured as empty custom units, so restore would write an empty unit file instead of masking the unit | `internal/core/automation/automation.go`, `internal/core/automation/restore.go` |
| Package names, unit names and file paths are written unquoted into the install script, whose lines call `sudo` | `internal/core/generator/scripts.go`, `internal/core/automation/restore.go` |
| Menu 4 (keys only) fails when `dist/` doesn't exist | `internal/ui/backup_integration.go`, `internal/core/backup/key.go` |
| Pressing `q` in the menu prints "Invalid choice. Please select 1-5." | `internal/ui/orchestrator.go` |
| The restore banner's date layout is `2006-01-09`, so the day always shows as `09` | `internal/core/backup/restore.go` |
| `FetchPackages` records error output as package names: it uses `CombinedOutput`, and the `sh -c` pipelines have no `pipefail`, so with `pacman` missing the command still exits 0 and `sh: 1: pacman: not found` becomes a package | `internal/platform/packages.go` |
| Timers are enabled by their name without `.timer`, so `systemctl enable --now cleanup` starts `cleanup.service` and never enables the timer | `internal/core/automation/restore.go` |
| The Debian fetch command writes and deletes the fixed files `/tmp/all.txt` and `/tmp/manual.txt`, clobbering existing files and racing in a shared `/tmp` | `internal/domain/constants.go` |
| Key IDs are the file name plus the path with `/` replaced by `_`, so `/a_b/c` and `/a/b/c` collide and one key is silently dropped | `internal/core/backup/key.go`, `unified_backup.go` |

When you fix one of these, remove its row here in the same PR.

## 6. Rules for every change

### 6.1 Keep this file current (mandatory)

If your change makes anything in this file wrong or incomplete, update this file **in the same PR**. A PR that leaves AGENTS.md outdated is not finished.

Update it when you:
- add, remove, rename or move a package or file listed in [§4.2](#42-package-by-package)
- change an import rule or a layer's job
- change a flow in [§4.3](#43-flows), a data format in [§4.4](#44-data-formats) or the encryption in [§4.5](#45-encryption)
- change how distros or package managers are added
- add or change a command, tool, dependency, CI workflow or convention
- fix a known bug or create a new intentional limitation ([§5](#5-intentional-behaviour-vs-known-bugs))

Then change the "Last verified" line at the top to today's date and the commit your PR is based on.

Claude Code (2.1.277 or later) loads this file automatically as long as there is no `CLAUDE.md` or `CLAUDE.local.md` in the repo or a folder above it. If you ever add one, put `@AGENTS.md` on its first line, or Claude Code stops reading this file.

### 6.2 Keep the README current (mandatory)

Every PR must leave `README.md` accurate. Before you open a PR, check the README against the code as it will be after your change. If anything in it is stale or wrong, fix it **in the same PR**, even if your change didn't cause it. A PR that leaves the README outdated is not finished.

Things that go stale most often: file and line counts, commands, file paths, menu options, output locations, supported distros, statements about tests or CI, and known limitations.

- Fix the facts and keep the README's structure and voice. Don't rewrite sections that are still correct.
- List the README statements you corrected in the PR description, so reviewers can check them.

### 6.3 Feature context files (mandatory)

Every new feature gets a context file at **`docs/context/<feature>.md`**, written in the same PR as the code. It must follow [`docs/context/TEMPLATE.md`](docs/context/TEMPLATE.md). Keep every section; write "None" if a section does not apply.

The context file is how a future session learns why the code looks the way it does. It must state clearly:
- the **design decisions**, with the alternatives that were rejected and why
- the **trade-offs** that were accepted
- the **intentional limitations**: behaviour that looks wrong or incomplete but is deliberate
- what is **left for later**, with VISION IDs, so nobody mistakes it for a bug or an unfinished job
- the **known issues**: real bugs not fixed yet, kept separate from the deliberate limits

What counts as a feature: a user-visible capability (a new backup section, a new command), support for a new distro family or package manager, or a subsystem other code relies on (the archive format, encryption, the plan engine).

Rules:
- Name files in kebab-case after the feature, for example `docs/context/gpg-export.md` or `docs/context/package-mapping.md`.
- Changing an existing feature's behaviour means updating its context file: decisions, limitations, "left for later" and the changelog row.
- A pure bug fix doesn't need a new context file. If the feature has one, move the bug out of *Known issues* and add a changelog row. If it has none, say so in the PR description.
- Features that existed before this rule have no context files yet. Whoever next adds to or changes the behaviour of one of them (anything beyond a pure bug fix) writes its context file in that PR.
- Before you edit a feature, read its context file. Treat its *Intentional limitations* and *Left for later* sections as decisions, not mistakes.

### 6.4 Keep the vision doc in sync

When you implement or change a feature that has an ID in `docs/vision/VISION.md`, update its Status cell (⬜, 🟡 or ✅) in the same PR, and list the IDs in the PR description. New ideas that are not in the catalogue get a new row with the next free ID in the right group.

### 6.5 Tests (mandatory when relevant)

When you work on a feature or a fix and tests are relevant, write them **in the same PR**. A PR that changes behaviour without a test that would catch it breaking is not finished. Docs-only and formatting-only changes don't need tests.

- **Unit tests** cover one package's logic. Make them table-driven where it fits. Keep larger fixtures, such as os-release files or long recorded command output, in a `testdata/` folder next to the package; a few lines of fake output can stay inline in the test.
- **Integration tests** cover a flow across packages, such as backup then restore. Name them `TestIntegration...`, put them in `*_integration_test.go` files, and start them with `if testing.Short() { t.Skip("integration test") }`. CI runs unit tests (`-short`) and integration tests (`-run '^TestIntegration'`) as separate steps, both with `-race` and `-shuffle=on`.
- **Stay hermetic.** Never read the real `~/.ssh`, `~/.gnupg` or home folder, never write outside temporary folders, and use no network or `sudo`. `internal/testutil` provides `FakeHome`, `WorkDir` (generated files go to `dist/` in the current folder) and `FakePATH` (fake commands plus links to only the real tools you name, so host tools can't leak in).
- **Seams.** Code that reads the host goes through an unexported package variable that tests can replace: `osReleaseFiles` (platform), `systemdDir` and the cron paths (automation), `detectDistro` and `runAutomationBackup` (backup), and `showOptions` (ui). Production code never reassigns them. Use the same pattern for new host access, and restore the old value with `t.Cleanup`.
- **Known bugs** get a test for the *correct* behaviour that starts with `t.Skip("known bug (AGENTS.md §5): <row>; remove this skip in the PR that fixes it")`. Never assert buggy behaviour as correct. When you fix a bug, remove its skip and its §5 row in the same PR.
- Go map order is random: check contents rather than order, or sort keys before comparing generated output.

### 6.6 Code style

- Write simple, readable Go. No clever one-liners or deep abstractions; small functions with clear names.
- Handle edge cases: empty input, missing files, missing commands, permission errors, partial failures.
- Wrap errors with context (`fmt.Errorf("reading %s: %w", path, err)`). Don't panic in library code.
- Never pass data from the system or an archive through `sh -c`. Run host commands with `exec.Command(name, args...)` and separate arguments.
- When writing text into the generated install script, shell-quote every value that came from the system or an archive (single quotes, with embedded quotes escaped). Never interpolate it raw.
- Keep `internal/domain` free of I/O.
- Check the error from `Close()` on anything you write (files, gzip and tar writers); errcheck enforces this. For a file opened read-only, `defer func() { _ = f.Close() }()` is fine.
- gosec flags directory modes above 0750 and file modes above 0600. Use the tight mode where you can (always for keys and `~/.ssh`). Where a wider mode is right, such as the install script's 0755, add `//nolint:gosec // <reason>`. Every `//nolint` must name the linter and give a reason (nolintlint).
- Comment only where the intent isn't obvious from the code.

### 6.7 Commits and pull requests

- Commit subjects use Conventional Commits without a scope: `<type>: <Message>`, with the first letter after the colon capitalised. Example: `fix: Skip wants symlinks when scanning systemd units`. Older commits in the history use scopes such as `docs(readme):`; don't copy them.
- Allowed types: `feat`, `fix`, `refactor`, `docs`, `style`, `test`, `chore`, `perf`, `build`, `ci`.
- One-line subject only, no body. No `Co-Authored-By` or AI attribution trailers.
- Branch off `main` and open PRs against `main`; never commit to it directly. Some clones have a stale local `origin/HEAD` pointing at the old `phoenix/packages` branch. If tools report that as the main branch, run `git remote set-head origin -a`.
- The PR description lists the VISION IDs touched and links the context files added or changed.

## 7. Pull request checklist

Copy this into the PR description and tick each item:

```markdown
- [ ] CI is green: tidy check, build, vet, tests, gofmt, golangci-lint, govulncheck
- [ ] Tests added or updated for the changed code
- [ ] AGENTS.md updated, or still accurate (§6.1)
- [ ] `docs/context/<feature>.md` added or updated from TEMPLATE.md, or the PR says why not (§6.3)
- [ ] VISION.md status updated for the IDs touched (§6.4)
- [ ] README checked against the code, and anything stale fixed (§6.2)
- [ ] Archive format changes called out (old backups affected?)
```
