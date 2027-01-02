# AGENTS.md

Instructions for AI coding agents (and the humans working with them) on SysReplicate. Read all of it before changing anything.

> **Last verified against the code:** 2027-01-02, commit `3cba396` on `main`.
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

SysReplicate is a Linux-only Go program for people who reinstall or switch distributions. On the old system it packs SSH/GPG keys, a fixed list of dotfiles plus the app settings in `~/.config` (shell history and `.npmrc` only if the user says yes), the packages the user chose (by name), custom systemd units (`.service`, `.timer` and `.target` only) and cron files (the user's crontab and system cron) into one tarball. On the new system it writes keys and dotfiles back, and generates a shell script, for the new system's distro family, that reinstalls packages and copies the automation files into place from a folder restore writes beside it.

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
| Lint, as CI does | `golangci-lint run` (golangci-lint v2.16.0, config in `.golangci.yml`) |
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
| `workflows/ci.yml`, Test | Pull requests, pushes to `main`, manual | `go mod tidy -diff`, `go mod verify`, build (amd64 and arm64), vet, then unit tests (`-short`) and integration tests (`-run '^TestIntegration'`) as separate steps, both with `-race -shuffle=on`. Runs twice: on the exact `go.mod` version and on the latest stable Go |
| `workflows/ci.yml`, Lint | Pull requests, pushes to `main`, manual | gofmt and golangci-lint v2.16.0 (on Go 1.27.x) on every tracked Go file |
| `workflows/govulncheck.yml` | Pull requests, pushes to `main`, weekly, manual | govulncheck v1.11.0 with the latest stable Go |
| `dependabot.yml` | Monthly, 7-day cooldown | One grouped PR for GitHub Actions, one for Go modules |

Decisions in the CI setup that are deliberate, not gaps:
- gofmt runs as its own step, not as a golangci-lint formatter, so CI checks exactly what `gofmt -l` reports locally. The golangci-lint step still runs when only gofmt failed, so both kinds of problem show at once.
- The lint job pins Go to 1.27.x instead of `stable`, because golangci-lint can't load packages built by a newer Go than the one it was compiled with. Bump that Go version and the golangci-lint `version` together, by hand. Dependabot updates neither, nor the govulncheck version.
- `ci.yml` can be started by hand from the Actions tab, for example to check `main` after a Go or golangci-lint update.
- govulncheck uses the latest Go instead of the `go.mod` minimum, which would report standard library advisories already fixed in newer releases. Advisories it lists as "not called" don't fail the job.
- Actions are pinned to full commit SHAs with a version comment. Keep that form when editing; Dependabot updates them after a 7-day cooldown.
- A new push to a pull request cancels that PR's previous run. Every push to `main` gets its own run.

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
  generator --> util[internal/util]
  automation --> util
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
| Core | `internal/core/automation` | Detect, pack and restore systemd units and cron: the restore commands and the files they copy | May use domain, util |
| Core | `internal/core/generator` | Install scripts, keys-only and dotfiles-only tarballs, package JSON | May use automation, domain, util |
| Host access | `internal/platform` | Distro detection and package listing (runs host commands) | May use domain only |
| Types | `internal/domain` | Structs, paths, shell command strings, scan lists | No I/O, no imports from other internal packages |
| Helpers | `internal/util` | Levelled logger, shell quoting for generated scripts | No imports from other internal packages |
| Test helpers | `internal/testutil` | Fake home, fake PATH, file and tarball helpers for tests | Imported only by `_test.go` files |

Keep imports pointing downward as in the diagram. Never import `ui` or `tui` from core code.

The table describes the intended layering. Two places in today's code break it; don't copy them:
- `backup.GetCustomPaths` (core, `key.go`) prompts on stdin with its own `bufio.Scanner`. The `ui` functions use a second scanner on the same stdin, so piped input can be lost between them. Keep this in mind when testing with fed-in stdin.
- `ui.RunPackageReplication` writes the menu 3 output files itself (`MkdirAll`, `WriteFile`) instead of leaving that to core code.

### 4.2 Package by package

| Package | File | What it holds |
|---|---|---|
| `cmd/sysreplicate` | `main.go` | `main()` calls `ui.Run()` |
| `internal/ui` | `orchestrator.go` | `Run()`: checks `runtime.GOOS` (Linux only), shows the menu, maps choices 1–5 to functions, and returns quietly when the user quits (`tui.Quit`) |
| | `backup_integration.go` | `RunUnifiedBackup`, `RunRestore`, `RunKeysBackup`, `RunDotfileBackup`, `RunPackageReplication`: prompts with `bufio.Scanner` on stdin, then calls core code. `askSensitiveDotfiles` asks menus 1 and 5 whether to add shell history and `.npmrc`; menu 1 runs the backup through `createUnifiedBackup`. `RunRestore` passes the system it runs on, from `detectDistro`, to the restore |
| | `passphrase.go` | `readPassphrase`: reads the next line from the menu's stdin scanner, with typing hidden while stdin is a terminal (`hideTyping`), so piped input and Ctrl+D behave as before. See [`docs/context/key-backup.md`](docs/context/key-backup.md) D8 |
| | `echo_linux.go`, `echo_other.go` | `disableEcho`: turns the terminal's echo off through termios (`golang.org/x/sys/unix`) and on again; catches Ctrl+C, `Ctrl+\`, SIGTERM and SIGHUP meanwhile, shows typing again and ends by that signal (`endBySignal`). Off Linux it only returns an error, so the binary still builds there |
| `internal/tui` | `model.go`, `tea.go` | Bubble Tea `model` and `PublicOptions(list) (int, error)`, which returns the chosen item (1-based), or `Quit` (0) when the user presses `q` or Ctrl+C |
| | `components.go`, `styles.go` | `PrintTitle`, `PrintText`, `PrintError` and render helpers |
| `internal/core/backup` | `unified_backup.go` | `UnifiedBackupData` (the archive's JSON; embeds `domain.Distro`, so the distro fields sit at the top level) and `UnifiedBackupManager.CreateUnifiedBackup`: detect distro, list packages, encrypt keys, scan dotfiles (`backupDotfiles`, which leaves out the keys it just encrypted and prints the files with `printDotfiles`), detect automation, write the tarball. `printWarnings` prints each line of an error as a warning |
| | `restore.go` | `RestoreManager.RestoreFromBackup`: read and hash-check the JSON, `checkEntry` (rejects dotfile entries outside `$HOME`), `decryptKeys` (all keys in memory, before any file is written), `writeKeys` (new folders 0700, each key gets its recorded mode), extract regular files under `dotfiles/` into `$HOME` (`replaceFile`: a temporary file renamed over the old one, so programs that have it open or mapped don't crash; links at the target are followed), `warnAboutTarget` (the target's family is unknown or differs from the backup's, or AUR packages can't go on it), generate the install script for the target's family, print real counts. See [`docs/context/distro-detection.md`](docs/context/distro-detection.md) |
| | `encrypt.go` | `DeriveKey` (Argon2id), `NewKeyDerivationParams`, `EncryptFile` (AES-256-GCM), `HashPayload`, `VerifyHash` |
| | `key.go` | `BackupManager.CreateBackup` (keys-only backup; creates `dist/`), `encryptKeyFiles` (used by both backups; keys stored under their path; skips non-regular files and files over 64 MiB), `processCustomPaths`, `GetCustomPaths` (prompts for extra key paths) |
| | `search.go` | `searchStandardLocations`, `discoverKeyFiles` and `collectKeyFiles` (every regular file in a key folder, following symlinks; real folders before linked ones; lock files and GnuPG's `random_seed` skipped). See [`docs/context/key-backup.md`](docs/context/key-backup.md) |
| | `dotfile_scanner.go` | `ScanDotfiles(includeSensitive, keyPaths)`: the files in `domain.DotfilePaths` (plus `SensitiveDotfilePaths` on a yes), and every file in listed folders such as `~/.config` (`walk`). `excluded` leaves out, quietly, listed names and paths, Chromium-family browsers (`isChromiumBrowser`), empty lock files (`isRuntimeLock`), the files in `keyPaths` (keys the backup already encrypted) and, on a no, names like shell history or npm settings (`isSensitiveName`). Credential stores and private key files (`isCredential`) are skipped with a warning unless they hold keys (`holdsKeys`). Links inside folders, special files and files over 16 MiB (`maxDotfileSize`) are skipped too. Returns the files plus an error naming what it skipped. Binary files are included. See [`docs/context/dotfiles.md`](docs/context/dotfiles.md) |
| | `dotfiles_backup.go` | `DotfileBackupManager.CreateDotfileBackup` (dotfiles-only tarball) |
| `internal/core/automation` | `automation.go` | `AutomationManager`, `DetectAutomation`, `isCustomSystemDUnit` (regular files and links outside the package dirs and the Nix store; masked units and aliases are not custom), `readFileContent` (regular files only, with their mode). See [`docs/context/automation.md`](docs/context/automation.md) |
| | `scanner.go` | `detectSystemDUnits` (top of `/etc/systemd/system` only; `.service`, `.timer` and `.target`), `enabledUnits` (names linked from `*.wants`, `*.requires` and `*.upholds`, and units with an alias), `isSnapUnit` (units snapd wrote are skipped), `detectCronjobs` (`crontab -l` through `readUserCrontab`, `/etc/crontab`, `/etc/cron.d`) |
| | `backup.go` | `BackupAutomation` (writes unit and cron files into the tarball), `ValidateAutomationData` |
| | `restore.go` | `GenerateRestorationCommands` (quoted, guarded `install`, `systemctl` and `crontab` lines; enables only units that were enabled; skips the user crontab when run as root), `restoreMode` (recorded mode without group or other write), `WriteRestoreFiles` (the files those lines copy, into `automation/` beside the script), `unitFile` and `cronFile` (one layout for the archive and that folder) |
| `internal/core/generator` | `scripts.go` | `GenerateInstallScript(baseDistro, packages, automation, path)`: official, AUR, Flatpak and Snap sections in that order, each installed in one batch with a one-at-a-time retry (`writeInstall`); sets up yay (repos, then the AUR), Flatpak or snapd when missing, or skips that source (`writeManagerSection`); on Arch, snapd comes from the repos or else through yay, which is set up first when there was no AUR section (`archSnapdSetup`); off Arch, AUR packages are listed as not installed (`SkippedAURPackages`); leaves out names that start with `-`; lists the packages that failed and exits 1; also writes the automation files beside the script; for an unknown family it skips packages but still restores automation. See [`docs/context/install-script.md`](docs/context/install-script.md) |
| | `archive.go` | `WriteTarGz` (writes a 0600 .tar.gz and deletes it if any step, closing included, fails), `AddFileToTar` (reads the whole file, so a file that changes during the backup can't break the archive), `CreateBackupTarball` (keys-only), `CreateDotfilesBackupTarball` |
| | `metadata.go` | `GenerateMetadata(distro, packages)` (package JSON for menu option 3) |
| `internal/platform` | `distro.go` | `knownDistros` map, `DetectDistro() domain.Distro` (ID, family, `VERSION_ID`, `VARIANT_ID`), `IsImmutableDistro()`. See [`docs/context/distro-detection.md`](docs/context/distro-detection.md) |
| | `packages.go` | `FetchPackages(baseDistro) (map, error)`: runs the family's listers (`nativeListers`), plus Flatpak and Snap when they're installed; sorts and deduplicates names, leaves out a source with no packages, and returns an error naming every source it couldn't list. `commandOutput` runs a command without a shell, with `LC_ALL=C`, and reads stdout only. See [`docs/context/package-lists.md`](docs/context/package-lists.md) |
| | `package_managers.go` | One lister per package manager and its parser: `apt-mark showmanual`, `pacman -Qqen`/`-Qqem`, `dnf -q repoquery --userinstalled`, `xbps-query -m`, rpm minus zypper's `AutoInstalled`, apk's and Portage's world files, `nix-env -q`, `flatpak list`, `snap list` |
| `internal/domain` | `constants.go` | Output paths (except the keys-only tarball path, hard-coded in `key.go`), install command strings per family plus `AURInstallCmd` (yay), the files where openSUSE, Alpine and Gentoo record the packages the user chose, `DotfilePaths`, `SensitiveDotfilePaths`, `DotfileExcludedNames`, `DotfileExcludedPaths`, `DotfileCredentialPaths`, key locations, package-managed systemd dirs (including the Nix store) |
| | `metadata.go` | `SystemInfo`, `Distro` (with `Description()` for messages; not `String()`, which embedding would promote), `KeyDerivationParams`, `BackupData`, `EncryptedKey`, `Dotfile` (path, home-relative path, mode and size; the contents are only in the archive), `BackupMetadata` |
| | `automation.go` | `AutomationData`, `SystemDUnit`, `Cronjob` |
| `internal/util` | `logging.go` | `Logger` with Debug/Info/Warn/Error levels (used by the automation package) |
| | `shell.go` | `ShellQuote`: single-quotes a value for the install script (used by the automation and generator packages) |
| `internal/testutil` | `testutil.go` | `FakeHome`, `WorkDir`, `FakePATH`, `Umask`, `FullDiskPath` (a link to `/dev/full`, for testing write and close errors), and helpers to write files with exact modes and read or write `.tar.gz` archives |

### 4.3 Flows

**Menu 1, full backup** (`ui.RunUnifiedBackup`)
1. Prompt for the passphrase twice (`readPassphrase`, hidden on a terminal); warn if `platform.IsImmutableDistro()`; ask whether to add shell history and `.npmrc` (`askSensitiveDotfiles`, default no).
2. Prompt for extra key paths (`backup.GetCustomPaths`).
3. `CreateUnifiedBackup`: `NewKeyDerivationParams` → `DeriveKey` → `platform.DetectDistro` → `platform.FetchPackages` → `backupKeys` → `backupDotfiles` → `backupAutomation` → `createUnifiedTarball`.
4. Output: `dist/unified-backup-<timestamp>.tar.gz`.

**Menu 2, restore** (`ui.RunRestore`)
1. Prompt for the tarball path, a `y` confirmation and the passphrase (hidden on a terminal).
2. `RestoreFromBackup(path, passphrase, detectDistro())`: `extractBackupData` (checks `integrity.hash` if present, and refuses the archive if a dotfile entry points outside `$HOME`) → `decryptKeys` (when the backup holds keys, a wrong passphrase or a damaged key stops here, before any file is written; archives from before the passphrase lock skip their keys with a warning) → `writeKeys` → `restoreDotfiles` → `warnAboutTarget` → `generateInstallScript` (for the family of the system being restored on; it also writes `dist/automation/` from the JSON). The banner prints the backup's distro and this system's.
3. Output: keys written to their recorded absolute paths, dotfiles written into `$HOME`, `dist/restored_packages_install.sh`, which the user runs, and `dist/automation/`, which the script copies into `/etc` and `crontab`. The script finds that folder through its own path, so it can be run from any folder.

**Menu 3, packages only** (`ui.RunPackageReplication`): `detectDistro` → `FetchPackages` → `dist/sys-info/package.json` and `dist/setup.sh`.

**Menu 4, keys only** (`ui.RunKeysBackup`): passphrase → `backup.GetCustomPaths` → `BackupManager.CreateBackup` → `dist/key-backup-<timestamp>.tar.gz`, creating `dist/` if needed. Menu 2 cannot restore this format.

**Menu 5, dotfiles only** (`ui.RunDotfileBackup`): `askSensitiveDotfiles` → `CreateDotfileBackup` → `dist/dotfile-backup.tar.gz` (unencrypted, overwritten each time). Menu 2 cannot restore this format.

### 4.4 Data formats

**Full backup tarball** (menu 1)

| Entry | Contents |
|---|---|
| `integrity.hash` | Hex SHA-256 of `unified_backup.json` (unkeyed) |
| `unified_backup.json` | `UnifiedBackupData`: timestamp, system info, encrypted keys, dotfile metadata (path, home-relative path, mode and size; not the contents), packages by source, automation data, distro, base distro, distro version and variant, key-derivation params |
| `dotfiles/<path relative to $HOME>` | Each dotfile, binary ones included, and each file backed up from `~/.config` |
| `automation/systemd/<unit>` | Custom unit files |
| `automation/cron/crontab`, `automation/cron/cron.d/<file>`, `automation/cron/user-crontab` | `/etc/crontab`, `/etc/cron.d` files and the user's `crontab -l`. Archives made before #39 used `automation/cron/<file name>` for all of them; restore reads the JSON, so both work |

Quirks of `unified_backup.json` that tests and readers must expect:
- The distro is at the top level: `distro`, `base_distro`, and `distro_version_id` and `distro_variant_id` (left out when os-release has none; archives made before #46 never have them). `system_info` holds `hostname`, `username` and `os`; in archives made before #46 it also has `distro` and `base_distro` keys that are always empty, as does the keys-only `backup.json`.
- `automation` is `null` when automation validation fails. Archives made before #39 have `null` on any system that had an enabled custom unit.
- `is_enabled` on units comes from the `*.wants`, `*.requires` and `*.upholds` links (always `false` before #39); `is_active` is always `false`. The user crontab's `path` is empty. Units and system cron files have a `mode` (omitted when 0, as in older archives).
- `encrypted_keys` is keyed by each key's original path. Archives made before #38 use other keys; restore reads `original_path`, so both work.
- `dotfiles` entries hold `path`, `real_path`, `mode` and `size`, in scan order. Archives made before #47 have `is_dir` (with an entry for `~/.config` itself), `is_binary` and `content` instead of `size`; restore reads the `dotfiles/` entries, so both work.
- `packages` keys come from `FetchPackages`: `official_packages`, `yay_packages` (Arch foreign packages), `flatpak_packages`, `snap_packages`. Each holds the bare names of the packages the user chose, sorted, with no versions or dependencies (`remote<TAB>app ID` for Flatpak). Archives made before #45 hold whatever the old commands printed, such as Debian's `pkg=version`.
  - A source with no packages is left out: Flatpak and Snap when the tool isn't installed, `yay_packages` when there are no foreign packages, `official_packages` for unknown families, and any list that couldn't be read. Archives made before #44 hold `[""]` for a missing Flatpak or Snap; the install script ignores blank names.

**Keys-only tarball** (menu 4): `integrity.hash` plus `backup.json` (`domain.BackupData`: timestamp, system info, encrypted keys, key-derivation params).

**Dotfiles-only tarball** (menu 5): `backup.json` (`domain.BackupMetadata`: timestamp, hostname, file metadata), plus each file at its `$HOME`-relative path, with no `dotfiles/` prefix and no hash.

Changing any of these formats breaks existing archives. Say so in the PR and the feature's context file.

### 4.5 Encryption

- Key derivation: Argon2id, time 3, memory 64 MiB, 4 threads, 32-byte key, 32-byte random salt (`encrypt.go`).
- Each key file is encrypted separately with AES-256-GCM. The nonce is prepended to the ciphertext and the result is base64-encoded into `EncryptedKey.EncryptedData`.
- Only the salt and cost settings are stored. The passphrase and derived key never touch disk.
- On a terminal the passphrase is typed without echo (`ui.readPassphrase`); piped input is read as a line.
- Dotfiles, package lists and automation files are **not** encrypted.

### 4.6 Distro families and package managers

`DetectDistro` reads the first readable file of `/etc/os-release`, `/usr/lib/os-release`, `/etc/lsb-release` and `/etc/issue`. It only parses `ID=`, `ID_LIKE=`, `VERSION_ID=` and `VARIANT_ID=` lines, which only os-release has, so in practice detection needs an os-release file. It tries `ID` and then each `ID_LIKE` entry against `knownDistros` and returns a `domain.Distro`: `ID`, `BaseDistro` (the family), `VersionID` and `VariantID`. Values lose surrounding spaces and single or double quotes.

- Base distros: `debian`, `arch`, `rhel`, `fedora`, `void`, `opensuse`, `alpine`, `nixos`, `gentoo`, or `unknown`.
- If no file can be read, `ID` and `BaseDistro` are `unknown`. If a file is read but has no `ID=` line, `ID` is an empty string.
- A backup records the distro it was made on; restore builds the install script for the distro it runs on (`ui.RunRestore` detects it). The families are compared, not the IDs.

Adding a distro family today means editing four places, which must stay in step:
1. `knownDistros` in `internal/platform/distro.go`
2. The install command constant in `internal/domain/constants.go`
3. The `switch` in `platform.nativeListers`, with a lister in `internal/platform/package_managers.go`
4. The `switch` in `officialInstallCmd` (`internal/core/generator/scripts.go`)

VISION.md Phase 1 replaces this with one `PackageManager` implementation per family.

### 4.7 Output, logging and errors

- Core backup and restore code prints progress with `fmt.Println` directly. New code should return results and errors and leave printing to `ui`; don't add more direct printing in core packages.
- The automation package logs through `util.Logger` (`automation.Log`) to stderr.
- Most core errors are wrapped with context (`fmt.Errorf("...: %w", err)`). The generator package mostly returns bare errors.
- Every archive is written through `generator.WriteTarGz`, which reports errors from closing the tar, gzip and file writers and deletes a half-written archive. `GenerateInstallScript` deletes a half-written script the same way.
- Per-item failures (one key, one dotfile, one package list) are printed as warnings and skipped rather than aborting the run. `FetchPackages` returns the lists it could read plus an error for the rest; `CreateUnifiedBackup` and `RunPackageReplication` print each line of it as `Warning: ...`. `ScanDotfiles` does the same for the dotfiles it skipped; both dotfile backups print them. Restore counts its warnings and ends with "finished with N warning(s)" instead of "completed successfully" when there were any. Its warnings include the ones `warnAboutTarget` prints about the system being restored on.
- Go map iteration order is random. `CreateUnifiedBackup` prints its per-source package counts in map order. `GenerateInstallScript` writes its sections in a fixed order, and restore writes keys sorted by path. Sort keys before asserting on map-ordered output in tests.
- The install script has no `set -e` and sticks to POSIX sh, so `sh install.sh` works too. Every step handles its own failure; packages that didn't install are collected with `add_failed`, and the script prints them and exits 1 at the end.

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

These are real defects, not design choices. Neither fix is small: telling package-provided cron files apart needs the package manager (VISION `ETC-05`, `ETC-06`), and proper different-username support is VISION `RST-07` (Phase 3). The list is not exhaustive: if you find a new one, add a row, plus a skipped test where practical (see [§6.5](#65-tests-mandatory-when-relevant)). Most rows already have a skipped test that checks the correct behaviour.

| Bug | Where |
|---|---|
| All of `/etc/crontab` and every non-empty `/etc/cron.d` file are captured and restored, including package-provided files | `internal/core/automation/scanner.go` |
| Keys are restored to the old machine's absolute paths (such as `/home/olduser/.ssh/...`), while dotfiles go to the new `$HOME`; a different username breaks key restore | `internal/core/backup/restore.go` |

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
- **Seams.** Code that reads the host goes through an unexported package variable that tests can replace: `osReleaseFiles` and the package record files `zyppAutoInstalledFile`, `apkWorldFile` and `portageWorldFile` (platform), `systemdDir` and the cron paths (automation), `detectDistro` and `runAutomationBackup` (backup), and `showOptions`, `detectDistro`, `isImmutableDistro`, `createUnifiedBackup` and `hideTyping` (ui). Production code never reassigns them. Use the same pattern for new host access, and restore the old value with `t.Cleanup`. Host commands (`FetchPackages`, `crontab -l`) are found on PATH, so tests replace them with `FakePATH`; the automation tests' `fakeTree` empties PATH so the real `crontab` can never run.
- **Known bugs** get a test for the *correct* behaviour that starts with `t.Skip("known bug (AGENTS.md §5): <row>; remove this skip in the PR that fixes it")`. Never assert buggy behaviour as correct. When you fix a bug, remove its skip and its §5 row in the same PR.
- Go map order is random: check contents rather than order, or sort keys before comparing generated output.

### 6.6 Code style

- Write simple, readable Go. No clever one-liners or deep abstractions; small functions with clear names.
- Handle edge cases: empty input, missing files, missing commands, permission errors, partial failures.
- Wrap errors with context (`fmt.Errorf("reading %s: %w", path, err)`). Don't panic in library code.
- Never pass data from the system or an archive through `sh -c`. Run host commands with `exec.Command(name, args...)` and separate arguments.
- When writing text into the generated install script, shell-quote every value that came from the system or an archive with `util.ShellQuote` (single quotes, with embedded quotes escaped). Never interpolate it raw. Quoting doesn't stop a command from reading a value that starts with `-` as an option, so leave such values out.
- Keep the install script POSIX sh (no bash arrays or `[[ ]]`): people run it with `sh`, which is dash on Debian and Ubuntu and BusyBox ash on Alpine.
- Keep `internal/domain` free of I/O.
- Check the error from `Close()` on anything you write (files, gzip and tar writers); errcheck enforces this. Write new archives with `generator.WriteTarGz`, which already does. For a file opened read-only, `defer func() { _ = f.Close() }()` is fine.
- gosec flags directory modes above 0750 and file modes above 0600. Use the tight mode where you can (always for keys and `~/.ssh`). Where a wider mode is right, add `//nolint:gosec // <reason>`. Every `//nolint` must name the linter and give a reason (nolintlint).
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
