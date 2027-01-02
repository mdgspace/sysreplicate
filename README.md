# SysReplicate — Linux setup snapshot for distro hoppers

A small Go program for people who reinstall or switch Linux distributions and want their keys, config files and app settings, package lists, and homemade services in one archive.

> **SysReplicate is a Linux-only setup snapshot.** It is not a disk clone, not Timeshift, and not a full home-folder backup. You pick an action from a terminal menu (entry point `cmd/sysreplicate/main.go`). There is no website, no flags, and no config file.

Build with Go 1.26.0 or newer (the `go.mod` minimum). Linux only: on macOS, Windows and other systems it prints an error and stops.

---

## TL;DR

- Five menu choices: full backup, restore, packages only, keys only, dotfiles only.
- Private keys are locked with a **passphrase** (the secret you type). That passphrase is never saved in the archive.
- Restore puts keys and config files back, then **writes a shell script** for packages and your services and cron jobs. It does not install packages for you.
- Linux flavours are grouped into **9 families** (Debian-like, Arch-like, and so on) so Ubuntu and Mint both use `apt`.
- Generated files go to `dist/` in the folder you run it from (gitignored in this repo). Restore overwrites files in your home folder after a single `y`.
- **31** Go source files and **20** test files. CI runs the unit and integration tests, builds, vets and lints every pull request, and runs govulncheck.

## Table of contents

- [1. Vision](#1-vision)
- [2. Ideas worth understanding](#2-ideas-worth-understanding)
- [3. Architecture](#3-architecture)
- [4. Quickstart](#4-quickstart)
- [5. Configuration](#5-configuration)
- [6. Directory tree](#6-directory-tree)
- [7. Interfaces](#7-interfaces)
- [8. Data model](#8-data-model)
- [9. Testing](#9-testing)
- [10. Further reading](#10-further-reading)
- [11. Roadmap and changelog](#11-roadmap-and-changelog)
- [12. Future advancements](#12-future-advancements)
- [13. FAQ](#13-faq)
- [14. Glossary](#14-glossary)

## 1. Vision

### 1.1 What it is

The handful of things you usually rebuild by hand after a new install: SSH/GPG keys, your shell and git files and app settings, “what packages did I have?”, and services you wrote yourself. Run it on the old machine, copy a `.tar.gz`, run it on the new one, then run the generated install script.

### 1.2 What it is not

| You might expect | What you get |
|------------------|--------------|
| Clone of the whole disk | Only the pieces above |
| All of your home folder | A few dotfiles and `~/.config`, without caches, browser profiles or known credential files |
| Packages installed automatically | A script you run yourself |
| Windows / macOS | Linux only |

### 1.3 Who it is for

People hopping distros (or reinstalling the same one). Not a backup product for “my laptop died and I need the last three years of photos.”

## 2. Ideas worth understanding

These are the design bets, not the menu labels. Details of files and formats are in [§7](#7-interfaces) and [§8](#8-data-model).

### 2.1 Derive the lock; never ship the key

**Constraint.** An archive full of SSH private keys cannot also contain the lock’s combination in plain text. An older version did that (a random key stored in JSON). Anyone with the tarball could open it.

**How it works.** You type a passphrase; on a terminal it isn’t shown. The program turns that into an encryption key using **Argon2id** — a slow, memory-hungry function so guessing passwords is expensive. Only a random salt and the cost settings are stored. Restore types the same passphrase and rebuilds the same key. When the backup holds keys, restore decrypts all of them before writing any file, so a wrong passphrase stops the restore with nothing changed. Code: `internal/core/backup/encrypt.go`.

**Analogy.** A hotel safe: the combination stays in your head. The safe only records which lock model it is.

**Limits.** A weak passphrase is still weak, and nothing checks its strength yet. Keys in archives made before this change can’t be decrypted; their dotfiles and package script still restore.

**Read next.** [Argon2 (Wikipedia)](https://en.wikipedia.org/wiki/Argon2) — why it is slow on purpose. [RFC 9106](https://www.rfc-editor.org/rfc/rfc9106.html) if you want the spec.

### 2.2 Lock the secrets; barcode the packing list

**Constraint.** Keys must stay secret *and* untampered. Package lists and shell configs are left readable so you can `tar` them and look. The JSON packing list still needs a cheap “did this file get corrupted?” check.

**How it works.** Key files are encrypted with **AES-GCM** (encrypt plus a tamper tag in one step). The packing list gets a **SHA-256** fingerprint saved as `integrity.hash`. Restore refuses a mismatch, and refuses any archive with a dotfile entry that points outside your home folder. The fingerprint covers the JSON only, not every file in the tarball. Code: `encrypt.go`, `unified_backup.go`, `restore.go`.

**Analogy.** A locked cash envelope plus a barcode on the packing list. The barcode catches a smudge in transit. It does not stop someone who reprints both the list and the barcode.

**Limits.** SHA-256 here is a checksum, not a keyed stamp. Dotfile-only archives have no fingerprint. If the hash file is missing, the check is skipped. Dotfiles and `~/.config` are stored unencrypted under `dotfiles/`. Shell history and `~/.npmrc` tokens go in only if you say yes.

**Read next.** [Galois/Counter Mode (Wikipedia)](https://en.wikipedia.org/wiki/Galois/Counter_Mode) — encrypt and authenticate together. [SHA-2 (Wikipedia)](https://en.wikipedia.org/wiki/SHA-2) — what a fingerprint is.

### 2.3 Map to a family, not a clone

**Constraint.** There are dozens of Linux names (Pop, Endeavour, Rocky). Teaching the program a unique install command for each one does not scale. Pop!_OS should still use `apt`.

**How it works.** It reads `/etc/os-release` (or `/usr/lib/os-release`), then a fallback list (`ID_LIKE`). Twenty names collapse to **nine families**. Ubuntu and Mint both become `debian`. A backup records the distro, its family, version and variant. Restore checks which distro it runs on and writes the install script with **that** family’s command, not the old one’s, and not one per pretty name. Code: `internal/platform/distro.go`, `internal/core/backup/restore.go`. Details: [`docs/context/distro-detection.md`](docs/context/distro-detection.md).

**Analogy.** Airline alliances: you follow the alliance boarding rules, not a unique ritual per paint job.

**Limits.** Package **names** are not translated. An Ubuntu backup restored on Fedora installs with `dnf`; names that are the same on both (`git`, `vim`) install, the rest fail and are listed when the script ends, and the restore warns about it. AUR packages are only installed on Arch-based systems; elsewhere they are listed. Flatpak apps and snaps install on any family. Every family records only the packages you chose, by name, so the install lines work when you restore on the same family (except NixOS: its install lines use the wrong channel name, and Nix package names aren’t always the attribute names `nix-env -iA` needs). Silverblue-style systems (read-only OS, updates like Git for binaries) get a warning when you back up; restoring onto one still writes an ordinary `dnf`/`apt` script. See [OSTree](https://en.wikipedia.org/wiki/OSTree).

**Read next.** [os-release(5)](https://www.freedesktop.org/software/systemd/man/250/os-release.html) — `ID` vs `ID_LIKE`.

### 2.4 Write a script; do not become root

**Constraint.** Reinstalling packages and copying files into `/etc` needs root. The snapshot tool should not. A failed package install should not abort restoring your home directory.

**How it works.** Restore writes keys and configs as you. Then it writes `dist/restored_packages_install.sh` with `sudo` lines, and your services and cron files into `dist/automation/` beside it. You run that file as yourself; it calls `sudo` where it needs to. The Go binary never calls `sudo`. Code: `internal/core/generator/scripts.go`, `internal/core/automation/restore.go`.

**Analogy.** Movers leave boxes in the hallway and a punch-list for the electrician. They do not open the breaker panel.

**Limits.** The script reads `dist/automation/` through its own path, so keep the two together. Every step is guarded, so one failure doesn't stop the rest. Each package source installs in one batch, then one package at a time if the batch fails. At the end the script lists the packages that didn't install and exits with status 1. Run with `sudo`, it leaves your crontab and AUR packages alone, rather than give your jobs to root or run yay as root, which yay refuses. On Arch that also skips snaps when snapd has to come from the AUR. Details: [`docs/context/install-script.md`](docs/context/install-script.md).

**Read next.** This split is local to those files. No external write-up; the paragraph above is the source.

### 2.5 Copy your services, not the distro’s

**Constraint.** `/etc/systemd/system` is full of shortcuts the package manager created. Copying those would snapshot Ubuntu’s Apache unit as if you wrote it, then fight Fedora’s package manager on restore.

**How it works.** A **systemd unit** is a service, timer or target file. Real files you placed at the top of `/etc/systemd/system` are kept. Shortcuts into `/usr/lib/systemd/system`, masked units (shortcuts to `/dev/null`), aliases, and units that snapd or NixOS generate are skipped. The shortcuts `systemctl enable` leaves in `*.wants/` folders tell which of your units were enabled, and the install script enables only those. Code: `internal/core/automation/`.

**Analogy.** Photocopy the notes in the margins, not the rented textbook.

**Limits.** Drop-in overrides (`*.service.d/`) and package services you enabled or masked aren’t carried over yet. systemd user units come back as files with `~/.config`, but aren’t enabled. A unit comes back without the program it starts, such as a script in `/usr/local/bin`. Templates (`foo@.service`) are copied but not enabled. Details: [`docs/context/automation.md`](docs/context/automation.md).

**Read next.** [systemd (Wikipedia)](https://en.wikipedia.org/wiki/Systemd) — units and where they live. [systemd.unit(5)](https://www.freedesktop.org/software/systemd/man/249/systemd.unit.html) — admin path vs package path.

## 3. Architecture

The program is a thin menu on top of backup, restore, and “what distro is this?” code. Domain types (paths, structs) do no disk I/O.

```mermaid
flowchart TD
  A[cmd/sysreplicate] --> B[ui.Run]
  B --> C{Linux?}
  C -->|no| E[error and stop]
  C -->|yes| D[terminal menu]
  D --> F1[full backup]
  D --> F2[restore]
  D --> F3[packages / keys / dotfiles]
  F1 --> G[dist/*.tar.gz]
  F2 --> H["home files + dist/*.sh"]
```

| Idea | Code |
|------|------|
| Derive, don’t store the key | `internal/core/backup/encrypt.go` |
| Lock secrets / barcode JSON | `unified_backup.go`, `restore.go` |
| Family mapping | `internal/platform/distro.go` |
| Script, don’t sudo | `generator/scripts.go` |
| Custom units only | `internal/core/automation/` |
| Menu | `internal/ui/orchestrator.go`, `internal/tui/` |

## 4. Quickstart

Need: Linux, Go 1.26+, and your distro’s package tools (`apt-mark`, `pacman`, `dnf`, `rpm`, …).

```bash
git clone https://github.com/mdgspace/sysreplicate.git
cd sysreplicate
go run ./cmd/sysreplicate
```

Or `go build -o dist/sysreplicate ./cmd/sysreplicate` then `./dist/sysreplicate`. There is no root `main.go`.

**Backup:** menu 1 → passphrase twice → `y` or Enter for shell history and `~/.npmrc` → Enter through extra key paths → copy `dist/unified-backup-*.tar.gz`.

**Restore:** menu 2 → path to the tarball → `y` → passphrase. Then:

```bash
chmod +x dist/restored_packages_install.sh
./dist/restored_packages_install.sh
```

The script ends with a list of any packages it couldn't install.

Use the same username on the new machine: keys are written back to their old absolute paths (such as `/home/olduser/.ssh/id_ed25519`), while dotfiles go to your current home. On another family, packages named differently there will miss: the restore warns, and the script lists them. Prefer a **full** backup if you want menu restore — key-only tarballs are not wired up yet.

## 5. Configuration

No settings by environment variable; the code only reads `$HOME` and `$USER` (or `$USERNAME` when `$USER` is empty). Paths are constants in `internal/domain/constants.go` (the keys-only path is in `internal/core/backup/key.go`).

| What | Where |
|------|--------|
| Generated files | `dist/` in the current folder |
| Full backup | `dist/unified-backup-<timestamp>.tar.gz` |
| Keys only | `dist/key-backup-<timestamp>.tar.gz` |
| Dotfiles only | `dist/dotfile-backup.tar.gz` (overwritten) |
| Package list | `dist/sys-info/package.json` |
| Package script | `dist/setup.sh` (menu 3) or `dist/restored_packages_install.sh` (menu 2) |
| Files the menu 2 script copies | `dist/automation/` (replaced on every restore) |

**Dotfiles backed up:** `~/.bashrc`, `~/.zshrc`, `~/.vimrc`, `~/.gitconfig`, `~/.profile`, and every file in `~/.config`, binary ones included. Left out of `~/.config` quietly: caches, logs, `node_modules`, empty lock files, editor and browser history, the logins and site data browsers and Electron apps keep, and browser profiles. Left out with a warning: links, files over 16 MiB, and known credential files (gcloud, the GitHub CLI’s and Copilot’s tokens, git’s credential store, SOPS age keys, rclone and others, and files named `*.key` or `*key.pem`). Type a credential folder at the extra key locations prompt to back it up encrypted instead. Shell history (`~/.bash_history`, `~/.zsh_history`, `~/.zhistory`, `~/.histfile`, fish’s) and `~/.npmrc` are added only if you answer `y`. None of it is encrypted, so tokens an app keeps among its settings are in plain text. Restore replaces each file rather than writing into it, so open apps don’t crash. Details: [`docs/context/dotfiles.md`](docs/context/dotfiles.md).

**Keys backed up:** every file under `~/.ssh/` and `~/.gnupg/`, subfolders included: keys with any name, `config` and `config.d/`, `known_hosts`, GnuPG’s private keys, public keyring (`pubring.kbx` or `public-keys.d/`), trust database and revocation certificates. Extra paths you type are taken whole: a file as is, a folder with everything in it. Symlinks are followed, and a linked file is saved as a copy. Sockets, pipes, lock files (`*.lock`), GnuPG’s `random_seed` and files over 64 MiB are skipped. All of it is encrypted with your passphrase. Details: [`docs/context/key-backup.md`](docs/context/key-backup.md).

**Packages recorded:** only the ones you chose, by name, without versions or the dependencies they pulled in: `apt-mark showmanual`, `pacman -Qqen` plus `pacman -Qqem` for the AUR, `dnf repoquery --userinstalled`, `xbps-query -m`, rpm’s list minus the packages zypper installed automatically, apk’s and Portage’s world files, and `nix-env -q`. Flatpak apps and snaps are added when those tools are installed. A list that can’t be read is skipped with a warning. Details: [`docs/context/package-lists.md`](docs/context/package-lists.md).

**Services and cron backed up:** your `.service`, `.timer` and `.target` files at the top of `/etc/systemd/system`, and whether each was enabled; your crontab, read with `crontab -l`; `/etc/crontab` and the files in `/etc/cron.d`, including ones packages installed. Files with nothing but comments are skipped. Each file comes back with its permissions, never writable by group or others. None of it is encrypted. Details: [`docs/context/automation.md`](docs/context/automation.md).

## 6. Directory tree

```text
cmd/sysreplicate/main.go     # start here
internal/
  ui/                        # menu wiring + prompts
  tui/                       # terminal UI
  core/backup/               # encrypt, pack, restore
  core/automation/           # systemd + cron
  core/generator/            # shell scripts + smaller tarballs
  platform/                  # distro + packages
  domain/                    # constants + structs
  util/                      # logging + shell quoting
  testutil/                  # test helpers: fake home, fake PATH
docs/
  vision/VISION.md           # long-term plan, every feature with an ID
  context/                   # per-feature design notes (TEMPLATE.md)
AGENTS.md                    # architecture and rules for contributors and AI agents
.github/                     # CI workflows + Dependabot
```

31 Go source files and 20 test files. No Docker or LICENSE on `main`.

## 7. Interfaces

The menu is a [Bubble Tea](https://github.com/charmbracelet/bubbletea) list: arrows or `j`/`k`, Enter to pick, `q` to quit.

### 7.1 Menu actions (5)

| Name | Gate | What it does |
|------|------|----------------|
| Create Complete System Backup (Recommended) | passphrase, confirmed; history and `.npmrc`? | One tarball: keys + configs + packages + homemade services |
| Restore System from Backup | file exists; `y`; passphrase | Writes keys/configs home; writes the install script and the service and cron files it copies |
| Generate package replication files only | none | JSON + `setup.sh` |
| Backup SSH/GPG keys only | passphrase, confirmed | Key tarball (no TUI restore yet) |
| Backup dotfiles only | history and `.npmrc`? | Config tarball, unencrypted (no TUI restore yet) |

## 8. Data model

### 8.1 Full backup tarball

| Inside the archive | What it is |
|--------------------|------------|
| `integrity.hash` | SHA-256 fingerprint of the JSON |
| `unified_backup.json` | Metadata, encrypted keys, the list of dotfiles (not their contents), package lists, automation data |
| `dotfiles/…` | Your config files and `~/.config`, plain text |
| `automation/…` | Homemade service/cron file bodies |

### 8.2 Distro families (20 names → 9 families)

| Names | Family | Install with |
|-------|--------|----------------|
| debian, ubuntu, linuxmint, pop | debian | `apt-get` |
| arch, manjaro, endeavouros | arch | `pacman` + `yay` (from your repos, or built from the AUR if missing) |
| rhel, centos, rocky, alma | rhel | `dnf` |
| fedora | fedora | `dnf` |
| void | void | `xbps-install` |
| opensuse, opensuse-leap, opensuse-tumbleweed, suse | opensuse | `zypper` |
| alpine | alpine | `apk` |
| nixos | nixos | `nix-env` |
| gentoo | gentoo | `emerge` |

Flatpak and Snap lists are recorded only when the program is installed. When the script needs yay, Flatpak or snapd and it's missing, it installs it first (on Arch, snapd comes from your repos or the AUR, so yay may be set up for it too). If that fails, it skips that source and lists its packages. The install command is the one for the family you restore on; AUR packages are listed instead of installed on families other than Arch.

## 9. Testing

Unit tests sit next to the code in `*_test.go` files; integration tests, such as a full backup and restore, are in `*_integration_test.go`. They never touch your real home folder or system: each test uses temporary folders, a fake `$HOME` and fake package managers.

```bash
go test ./...          # unit and integration tests
go test -short ./...   # unit tests only
```

CI runs both on every pull request, with the race detector on and the tests in random order. Known bugs have skipped tests that check the correct behaviour; the PR that fixes a bug removes its skip.

To try the program itself, build it with `go build -o dist/sysreplicate ./cmd/sysreplicate` and run a backup on a disposable machine.

## 10. Further reading

Start here if you want the ideas, not the file tree.

| Idea | Source | What you will learn |
|------|--------|---------------------|
| Slow passphrase → key | [Argon2 (Wikipedia)](https://en.wikipedia.org/wiki/Argon2) | Why guessing is expensive |
| Same, the spec | [RFC 9106](https://www.rfc-editor.org/rfc/rfc9106.html) | Parameters and Argon2id |
| Lock + tamper tag | [GCM (Wikipedia)](https://en.wikipedia.org/wiki/Galois/Counter_Mode) | Encrypt and authenticate together |
| Packing-list fingerprint | [SHA-2 (Wikipedia)](https://en.wikipedia.org/wiki/SHA-2) | Checksum vs a keyed stamp |
| Distro families | [os-release(5)](https://www.freedesktop.org/software/systemd/man/250/os-release.html) | `ID` and `ID_LIKE` |
| Read-only OS variants | [OSTree (Wikipedia)](https://en.wikipedia.org/wiki/OSTree) | Why `dnf install` is the wrong verb |
| Homemade services | [systemd (Wikipedia)](https://en.wikipedia.org/wiki/Systemd) | Units and file locations |
| Config files named `.foo` | [Hidden files (Wikipedia)](https://en.wikipedia.org/wiki/Hidden_file_and_hidden_directory) | What “dotfile” means on Unix |
| Terminal menu | [Bubble Tea](https://github.com/charmbracelet/bubbletea) | The UI library this repo uses |

This repo imports Bubble Tea, Lip Gloss, `golang.org/x/crypto` (Argon2) and `golang.org/x/sys` (to hide the passphrase while you type it). It reads systemd’s `os-release` and unit directories; it does not vendor systemd.

## 11. Roadmap and changelog

### 11.1 Shipped

| Phase | What |
|-------|------|
| 0–3 | Menu, package lists, encrypted keys, unified backup, homemade services |
| 4 | Code moved under `cmd/` and `internal/` |
| 5 | Passphrase-derived key; fingerprint file; no key stored in JSON |
| 6 | More distros; `ID_LIKE`; warning on Silverblue-style systems |

What to build next is [§12](#12-future-advancements). The long-term plan, with every planned feature, is in [docs/vision/VISION.md](docs/vision/VISION.md).

### 11.2 Recent history

| Merge | What landed |
|-------|-------------|
| PR #47 | `~/.config` is backed up without caches, browser profiles or known credential files; dotfiles are stored once, binary ones included; shell history and `.npmrc` only if you say yes; restore replaces files instead of writing into them |
| PR #46 | Restore writes the install script for the distro it runs on and warns when the families differ; backups record the distro’s version; snapd installs on plain Arch |
| PR #45 | Every family records only the packages you chose, by name; a list that can’t be read is a warning instead of error text saved as package names |
| PR #44 | The install script finishes on plain Arch: it installs each source in one batch, sets up yay from the AUR when needed, skips Flatpak and Snap when the old system had neither, and lists the packages that failed |
| PR #39 | Services and cron jobs back up and restore: each enabled unit once, files unpacked beside the script, only enabled units enabled |
| PR #38 | Every file in `~/.ssh` and `~/.gnupg` backed up, including the GnuPG public keyring |
| PR #37 | Restore checks the passphrase and archive paths before writing anything |
| PR #36 | golangci-lint on every Go file; archives and install scripts report write errors |
| PR #35 | Unit and integration tests, run in CI as separate steps |
| PR #34 | Every Go file gofmt-formatted; CI checks formatting on every Go file |
| PR #33 | `AGENTS.md`, the long-term vision doc and the feature context template |
| PR #32 | Dependency updates (Bubble Tea, Lip Gloss, `golang.org/x/crypto`); Go 1.26 minimum |
| PR #31 | CI: build, vet, tests, lint on changed code, govulncheck; Dependabot |
| PR #30 | More distros; immutable-OS warning |
| PR #29 | Passphrase lock; `integrity.hash` |
| #28 / PR #27 | Crash fixes, logging, cleaner layout |

## 12. Future advancements

What can still be built **in this repository**.

### 12.1 Carry drop-ins and the services you enabled

**Why now.** Restore brings back services you wrote, but not overrides in `*.service.d/` folders or package services you enabled, such as `sshd` or `cronie` (`internal/core/automation/`).

**What would land.** Drop-ins for every unit, and enabled and masked state read from systemd (VISION ETC-02, ETC-03).

**Done when.** After the script runs, `systemctl is-enabled` gives the same answers as on the old machine for the services you use.

### 12.2 Restore the smaller archives

**Why now.** Menu 2 only understands a full backup, not key-only or dotfile-only tarballs (`internal/core/backup/restore.go`).

**What would land.** Restore branches for those smaller archives.

**Done when.** Menu 2 accepts `key-backup-*.tar.gz` and `dotfile-backup.tar.gz`.

## 13. FAQ

**`go run main.go` fails.** Use `go run ./cmd/sysreplicate`.

**Windows binary against WSL files?** No. Run it inside Linux.

**Forgot the passphrase?** Keys are gone, and menu 2 won't restore a backup that holds keys. Configs and package lists in a full archive are still readable with `tar` (dotfiles are under `dotfiles/`).

**Restore merge or replace?** Replace, after `y`.

**Ubuntu packages on Arch?** The script installs them with `pacman`. Names that are the same on both install; the rest fail and end up in the list at the end, and the restore warns about it before you run anything. See [§2.3](#23-map-to-a-family-not-a-clone).

**Some packages didn't install?** The script lists them at the end and exits with status 1. A package may have been renamed or dropped, or come from a repository the new system doesn't have yet; install those by hand. AUR packages, and snapd on plain Arch, need the script run as yourself, not with `sudo`.

**A “Warning: listing …” line during backup?** That package list couldn’t be read: its tool is missing or failed, and the line says why. That list isn’t in the archive; everything else is.

**Something from `~/.config` missing after restore?** Caches, browser profiles, known credential files, links and files over 16 MiB are left out; the backup warns about each credential file, link and big file. Credentials come back if you typed their folder at the extra key locations prompt. If an app was open during the restore, it may have saved its old settings over the restored ones: log out and back in soon after restoring.

**Services or cron jobs missing after restore?** Run `./dist/restored_packages_install.sh` as yourself, not with `sudo`, and keep `dist/automation/` next to it. Cron jobs also need a cron service running: on Arch, `sudo systemctl enable --now cronie`.

**GnuPG doesn’t see the restored keys?** If `gpg-agent` or `keyboxd` was already running, run `gpgconf --kill all`. If `gpg -K` lists your keys but `gpg -k` shows no public keys, the two machines store public keys differently: a `use-keyboxd` line in `~/.gnupg/common.conf` that the old machine didn’t have hides the restored `pubring.kbx` (remove the line), and GnuPG 2.2 (Debian 12, Ubuntu 22.04) can’t read a newer `public-keys.d/` at all, so import your public keys again there.

**Is the encryption key in the tarball?** No. Only salt and settings. The key is rebuilt from your passphrase.

**Contributing.** [github.com/mdgspace/sysreplicate](https://github.com/mdgspace/sysreplicate). No license file on `main`. Do not commit `dist/`. Read [AGENTS.md](AGENTS.md) before opening a PR.

## 14. Glossary

| Term | Meaning here | Easy to mix up with |
|------|----------------|---------------------|
| Passphrase | The secret you type at backup and restore | A key file on disk |
| Family | Install style (`debian`, `arch`, …) | The pretty distro name |
| Full backup | One tarball of keys + configs + packages + homemade services | The only format menu 2 restores |
| Homemade unit | A service file *you* put in `/etc/systemd/system` | A shortcut the package manager created |
| Fingerprint | SHA-256 of the JSON packing list | Proof nobody could rewrite both files |
