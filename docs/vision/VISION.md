# SysReplicate long-term vision

> **Status:** living document, started 2026-12-23.
> This describes the finished product, not what `main` does today. For current behaviour, read the [README](../../README.md).

## Contents

- [1. The goal](#1-the-goal)
- [2. Who it is for](#2-who-it-is-for)
- [3. Principles](#3-principles)
- [4. How a hop works](#4-how-a-hop-works)
- [5. Feature catalogue](#5-feature-catalogue)
- [6. Distribution support](#6-distribution-support)
- [7. Architecture](#7-architecture)
- [8. Security and privacy](#8-security-and-privacy)
- [9. Quality and testing](#9-quality-and-testing)
- [10. Where we stand and how we differ](#10-where-we-stand-and-how-we-differ)
- [11. Roadmap](#11-roadmap)
- [12. Non-goals](#12-non-goals)
- [13. Open questions](#13-open-questions)
- [14. Glossary](#14-glossary)

---

## 1. The goal

SysReplicate should be the only tool anyone needs to move from one Linux distribution to another.

You run one command on the old system and get one encrypted archive. You install whichever distro you like, run one command there, review a plan, and you are back to work: same apps, same settings, same keys, same services. Anything that could not come across is listed with the command that fixes it. Nothing is dropped silently.

The test for the finished product: someone moving from Arch to Fedora, Ubuntu to openSUSE, or Fedora to NixOS should not need a second tool, a wiki page or their old shell history to finish the move.

### 1.1 The number we optimise

**Migration score.** For a pair of distros, the share of things the user set up on purpose (packages, apps, configs, services) that work on the target after one restore. It is measured in CI on recorded real-world systems for every supported pair and published in the README.

Supporting numbers:

| Measure | Target |
|---|---|
| Files lost during a hop | Zero, always |
| Time from fresh install to "back to work" | Under 30 minutes, excluding download time |
| Items needing manual action | Shown with an exact command each; trending down release by release |
| Mapping coverage | Share of a typical user's packages the mapping database can place on each target |

## 2. Who it is for

| Person | Situation | What they need from us |
|---|---|---|
| The distro hopper | Tries a new distro every few months | Fast, repeatable, any family to any family; "which distro fits my setup?" |
| The reinstaller | Same distro, fresh install after breakage or a major release | An exact rebuild, including repositories and system tweaks |
| The new-laptop owner | Moving to new hardware | Data, settings and apps, with driver differences handled |
| The cautious switcher | Wants to try a distro before committing | A dry-run plan and a VM test before wiping anything |
| The immutable convert | Moving to Silverblue, Bazzite, Aeon or NixOS | Translation to Flatpak, containers or declarative config |
| The tinkerer | Custom services, `/etc` tweaks, cron jobs | System-level changes found, shown as diffs and carried over |

Not the main audience: fleets of servers (Ansible's job) and people who need a disk image (Clonezilla's job).

## 3. Principles

1. **Never lose data.** Every overwrite keeps a copy. Every restore can be undone.
2. **Show before doing.** Nothing is installed or written until the user has seen the plan. Dry run is available everywhere.
3. **Nothing silently dropped.** Every item ends as *done*, *skipped by choice* or *needs you*, with a reason and a command.
4. **Secrets are safe by default.** Credentials are off unless chosen, and the whole archive is encrypted.
5. **One static binary.** No Python, no runtime, no internet needed to start a restore. The binary can travel inside the archive.
6. **Local first.** No account, no telemetry, no cloud unless the user points us at one.
7. **Root only where needed.** The tool runs as the user. Individual steps ask for privileges, and the plan shows which ones.
8. **Honest reporting.** Every guess carries a confidence level. Failures are reported, never hidden.
9. **Any family to any family.** Same-distro restore is the easy special case, not the design target.
10. **Play well with others.** Import from and export to chezmoi, home-manager and Ansible instead of locking users in.

## 4. How a hop works

```mermaid
flowchart LR
  A[Scan] --> B[Plan]
  B --> C[Back up]
  C --> D[Move]
  D --> E[Restore]
  E --> F[Verify]
  B -. compare targets .-> B
  E -. undo .-> E
```

| Stage | Where it runs | What happens |
|---|---|---|
| Scan | Old system | Find what the user set up on purpose |
| Plan | Old or new system | Work out how each item lands on a chosen target; compare several targets |
| Back up | Old system | Write one encrypted, verifiable archive |
| Move | Between machines | External drive, local network or remote storage |
| Restore | New system | Build the plan for *this* distro, review it, apply it with a journal |
| Verify | New system | Check that keys, services and apps work; list what is left |

The same flow as commands:

```bash
sysreplicate scan                                   # what would be captured
sysreplicate plan --to fedora                       # how it would land on Fedora
sysreplicate compare fedora opensuse-tumbleweed debian
sysreplicate backup /run/media/$USER/usb
sysreplicate verify /run/media/$USER/usb/sysreplicate-$USER

# ...install the new distro, log in, plug the drive in...

sysreplicate restore /run/media/$USER/usb/sysreplicate-$USER
sysreplicate undo                                   # if something went wrong
```

## 5. Feature catalogue

Every planned feature, grouped by stage. IDs are stable, so issues and pull requests can refer to them ("implements TR-03"). The **Phase** column points to [§11](#11-roadmap).

**Status:** ✅ exists and works · 🟡 exists but is broken or partial · ⬜ planned.
Tables without a Status column are entirely planned.

### 5.1 Scan: system profile (SYS)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| SYS-01 | Distro and family detection | `ID`, `ID_LIKE`, `VERSION_ID` and `VARIANT_ID` from os-release, mapped to a family | 0 | 🟡 no version recorded |
| SYS-02 | Immutable system detection | Check `/run/ostree-booted`, `transactional-update` and a read-only root instead of a list of names | 1 | 🟡 name list |
| SYS-03 | Hardware profile | CPU, GPU vendor and the driver in use, UEFI or BIOS, architecture | 2 | ⬜ |
| SYS-04 | Session profile | Desktop environment, window manager, Wayland or X11, display manager, init system, bootloader | 2 | ⬜ |
| SYS-05 | Locale, timezone, keyboard | So the target can be set up the same way | 2 | ⬜ |
| SYS-06 | Scan report | What would be captured, size per section, what is left out and why, sensitive items flagged | 1 | ⬜ |

### 5.2 Scan: software (PKG)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| PKG-01 | Native packages the user chose | Names only, no versions: `apt-mark showmanual`, `pacman -Qqen`, `dnf repoquery --userinstalled`, zypper's installed list minus `/var/lib/zypp/AutoInstalled`, `xbps-query -m`, `/etc/apk/world`, `/var/lib/portage/world`, Nix profile entries | 0 | 🟡 Arch only |
| PKG-02 | Foreign packages | AUR packages (`pacman -Qqm`), locally installed `.deb` and `.rpm` files, with their source where known | 0 | 🟡 AUR only |
| PKG-03 | Repositories | PPAs and third-party apt sources, COPR, RPM Fusion, EPEL, multilib, Chaotic-AUR, Packman, OBS repos, with their signing keys | 2 | ⬜ |
| PKG-04 | Package-manager settings | `pacman.conf` options, `dnf.conf`, apt preferences and pins, held or locked packages | 2 | ⬜ |
| PKG-05 | Flatpak | Apps per installation (user and system), remotes, pinned versions, permission overrides | 2 | 🟡 list only |
| PKG-06 | Snap | Snaps with their channel and whether they need `--classic` | 2 | 🟡 names only |
| PKG-07 | AppImages | Found in `~/Applications`, `~/.local/bin` and AppImageLauncher folders, with embedded update info | 2 | ⬜ |
| PKG-08 | Language tools | pipx, `pip --user`, `cargo install`, `npm -g`, `pnpm -g`, `go install`, gem, Composer global | 2 | ⬜ |
| PKG-09 | Version managers | rustup toolchains, nvm or fnm, pyenv, rbenv, asdf or mise tool versions | 2 | ⬜ |
| PKG-10 | Editor extensions | VS Code, VSCodium, Cursor, JetBrains plugins, Neovim plugin-manager lock files | 2 | ⬜ |
| PKG-11 | Desktop extensions | GNOME Shell extensions and their enabled state, KDE widgets, KWin scripts | 2 | ⬜ |
| PKG-12 | User-installed fonts | `~/.local/share/fonts` and `~/.fonts`, flagging fonts the target ships as packages | 2 | ⬜ |
| PKG-13 | Hand-built software | Contents of `/usr/local` and `/opt`, reported (and archived on request) with a warning | 2 | ⬜ |
| PKG-14 | Dependency pruning | Only top-level choices are recorded; the target's package manager resolves dependencies | 0 | 🟡 Arch and Debian only |

### 5.3 Scan: user configuration (CFG)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| CFG-01 | Shell and tool dotfiles | `.bashrc`, `.zshrc`, `.profile`, `.inputrc`, `.gitconfig`, `.tmux.conf`, `.vimrc` and similar | 0 | ✅ fixed list |
| CFG-02 | Full `~/.config` walk | Every app's settings, with built-in excludes for caches, logs, sockets and lock files | 0 | ⬜ listed but skipped today |
| CFG-03 | `~/.local/share` selection | App data that matters (applications, themes, fonts, keyrings) without caches and trash | 2 | ⬜ |
| CFG-04 | App catalog | Known settings locations for apps that live outside XDG folders, such as `~/.mozilla` and `~/.vscode` | 2 | ⬜ |
| CFG-05 | Flatpak app data | `~/.var/app/<id>` without cache folders | 2 | ⬜ |
| CFG-06 | Browser profiles | Firefox family (Firefox, LibreWolf, Zen, Waterfox), Chromium family (Chrome, Chromium, Brave, Vivaldi, Edge) and Thunderbird; caches stripped; marked sensitive | 2 | ⬜ |
| CFG-07 | Shell history | bash, zsh, fish and atuin; sensitive and off by default | 0 | 🟡 always on, plain text |
| CFG-08 | User excludes and includes | Add or drop paths in the config file or the TUI | 1 | ⬜ |
| CFG-09 | Per-app selection | TUI list of detected apps with sizes; tick what to bring | 2 | ⬜ |

### 5.4 Scan: desktop (DSK)

| ID | Feature | Detail | Phase |
|---|---|---|---|
| DSK-01 | GNOME | `dconf dump`, filtered to values the user changed | 2 |
| DSK-02 | KDE Plasma | Plasma, KWin, Konsole, colour schemes, global shortcuts (`kglobalshortcutsrc`), panel layout | 2 |
| DSK-03 | Xfce, Cinnamon, MATE, LXQt | xfconf channels and each desktop's own settings | 3 |
| DSK-04 | Tiling WMs and bars | Hyprland, Sway, i3, Waybar, Polybar, Rofi, dunst, mako (captured by CFG-02, described in the app catalog) | 2 |
| DSK-05 | Look and feel | GTK and Qt themes, icon and cursor themes, wallpapers, font settings | 2 |
| DSK-06 | Defaults and autostart | Default apps (MIME), `~/.config/autostart`, user `.desktop` launchers | 2 |
| DSK-07 | Cross-desktop notes | When source and target desktops differ, say what will not carry over and suggest equivalents | 3 |

### 5.5 Scan: credentials (SEC)

Every item here is off by default and always stored encrypted.

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| SEC-01 | SSH | All of `~/.ssh` (keys with any name, `config`, `known_hosts`, `authorized_keys`), skipping sockets and control-master files | 0 | 🟡 matched by file name |
| SEC-02 | GPG | `gpg --export-secret-keys`, public keys and `--export-ownertrust`, so it works with keyboxd, `pubring.kbx` and old keyrings alike | 0 | 🟡 public keyring missed |
| SEC-03 | Password store | `~/.password-store` for pass and gopass | 2 | ⬜ |
| SEC-04 | Keyrings | GNOME Keyring and KWallet files | 2 | ⬜ |
| SEC-05 | Cloud and developer credentials | `.aws`, `.kube`, gcloud, `.docker/config.json`, `.netrc`, `.npmrc`, `.pypirc`, git credential store, GitHub CLI | 2 | 🟡 `.npmrc` stored in plain text |
| SEC-06 | Custom key locations | Extra paths the user adds | 0 | ✅ |
| SEC-07 | Suggest regeneration | Point out keys that are better re-created on the new machine, such as machine-bound tokens | 3 | ⬜ |

### 5.6 Scan: system configuration (ETC)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| ETC-01 | Custom systemd units | Units the user wrote in `/etc/systemd/system`, ignoring package symlinks and `*.wants` duplicates | 0 | 🟡 fails on duplicates |
| ETC-02 | Drop-in overrides | `*.service.d/*.conf` for any unit, including package-provided units | 1 | ⬜ |
| ETC-03 | Enabled state | Enabled and masked units for system and user, read from `systemctl` | 1 | ⬜ |
| ETC-04 | systemd user units | `~/.config/systemd/user` and the user services and timers that are enabled | 2 | ⬜ |
| ETC-05 | Cron | `crontab -l` for the user; entries the user added to `/etc/crontab` and `/etc/cron.d` | 0 | 🟡 Debian path only |
| ETC-06 | Modified `/etc` files | Files the user changed, found through the package manager (`pacman -Qii` backup files, `debsums -ce`, `rpm -Va`) and stored as diffs against package defaults | 3 | ⬜ |
| ETC-07 | Users and groups | Supplementary groups (docker, libvirt, wheel or sudo, dialout, video) and the default shell | 2 | ⬜ |
| ETC-08 | Hostname and hosts | `/etc/hostname` and custom `/etc/hosts` entries | 2 | ⬜ |
| ETC-09 | Network | NetworkManager connections (Wi-Fi, VPN, WireGuard), systemd-networkd, netplan; opt-in and encrypted | 2 | ⬜ |
| ETC-10 | Firewall | ufw, firewalld or nftables rules | 3 | ⬜ |
| ETC-11 | Storage references | fstab and crypttab entries for data disks (by UUID), kept as reference only | 2 | ⬜ |
| ETC-12 | Small system tweaks | `sysctl.d`, udev rules, `modprobe.d`, `sudoers.d`, kernel command-line additions, zram and swap | 3 | ⬜ |
| ETC-13 | Printers and scanners | CUPS queues and the drivers they use | 4 | ⬜ |

### 5.7 Scan: containers, VMs and games (CTR)

| ID | Feature | Detail | Phase |
|---|---|---|---|
| CTR-01 | Podman and Docker | Images in use (name and tag), named volumes on request (they can be large), compose file locations | 3 |
| CTR-02 | Distrobox and Toolbox | Container definitions so they can be recreated, plus their exported apps | 3 |
| CTR-03 | libvirt VMs | Domain and network XML; disk image paths reported and copied only on request | 3 |
| CTR-04 | Games | Steam library folders, Proton-GE and other compatibility tools, Lutris, Heroic, Bottles, MangoHud configs | 3 |

### 5.8 Scan: personal files (DATA)

| ID | Feature | Detail | Phase |
|---|---|---|---|
| DATA-01 | XDG user folders | Documents, Pictures and the rest, found by their localised names; opt-in; restored into the target's matching folders | 2 |
| DATA-02 | Size budget | Show sizes before backup, warn about very large folders, let the user drop them | 2 |
| DATA-03 | Other folders | Any path the user adds, such as `~/Projects` or `~/Games` | 2 |

### 5.9 Plan and compare (PLN)

| ID | Feature | Detail | Phase |
|---|---|---|---|
| PLN-01 | Plan for a target | `plan --to <distro>[:<version>]`, from the live system or from an archive | 1 |
| PLN-02 | Plan as data | A list of actions with status, method and confidence; saved as JSON, editable and re-runnable | 1 |
| PLN-03 | Item states | Native (same name) · native (mapped) · verified in the target's index · Flatpak · container · manual · skipped by choice | 3 |
| PLN-04 | Compare targets | `compare fedora opensuse debian` gives a migration score per target and lists the biggest gaps | 3 |
| PLN-05 | Readiness report | Markdown or HTML summary: what comes over, how, and what needs the user | 3 |
| PLN-06 | Interactive review | TUI screen to accept, change or drop each item before anything is applied | 2 |
| PLN-07 | Version-aware planning | Warn about big version jumps (Python, GNOME, KDE) that can break configs | 4 |
| PLN-08 | Re-plan later | Re-run an old archive against a target to pick up packages that have appeared since | 4 |

### 5.10 Translate (TR)

This is where SysReplicate should be better than anything else.

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| TR-01 | Target detection at restore | The install plan is built for the distro being restored on, never the source | 0 | 🟡 uses the source distro |
| TR-02 | Mapping database | Built offline in CI from the Repology database dump (project to binary package names for each repository), shipped inside the binary and updatable | 3 | ⬜ |
| TR-03 | Resolver chain | Tried in order: (1) same name exists, (2) Repology project, (3) AppStream component ID, (4) provided binary or file (`pacman -F`, `apt-file`, `dnf provides`), (5) curated exceptions, (6) Flatpak, (7) container, (8) manual | 3 | ⬜ |
| TR-04 | One-to-many and many-to-one | Handle split packages (Debian `-dev`, `-doc`, `lib*`) and merged ones | 3 | ⬜ |
| TR-05 | Confidence levels | Every mapping says how sure it is; low-confidence items require review | 3 | ⬜ |
| TR-06 | User overrides | `~/.config/sysreplicate/mappings.toml` wins over the database | 3 | ⬜ |
| TR-07 | Community mappings | A simple way to report a wrong or missing mapping, reviewed and merged into the database | 4 | ⬜ |
| TR-08 | Package groups | `base-devel`, `build-essential` and `@development-tools`, and similar sets | 3 | ⬜ |
| TR-09 | Repositories to enable | Flathub, RPM Fusion, multilib, Packman, EPEL, universe or non-free, based on what the plan needs | 3 | ⬜ |
| TR-10 | Drivers and codecs | Detect the GPU and choose the target's own method (`akmod-nvidia`, `nvidia-dkms`, `nvidia-driver-*`, Mesa and Vulkan packages, codec packages) instead of mapping names | 3 | ⬜ |
| TR-11 | Service names | `sshd` or `ssh`, `cronie` or `cron`, and other units named differently per distro | 3 | ⬜ |
| TR-12 | System roles | Admin group (wheel or sudo), firewall (ufw or firewalld), network backend, display manager | 3 | ⬜ |
| TR-13 | Non-systemd targets | Void (runit), Alpine and Gentoo (OpenRC): convert simple services, list the rest | 4 | ⬜ |
| TR-14 | Immutable targets | Fedora Atomic, Bazzite, openSUSE Aeon and MicroOS, SteamOS: Flatpak first, then Toolbox or Distrobox, and layering (`rpm-ostree`, `transactional-update`) last | 3 | 🟡 warning only |
| TR-15 | NixOS target | Produce `configuration.nix` and home-manager modules instead of imperative installs | 4 | ⬜ |
| TR-16 | Container fallback | A package with no native or Flatpak equivalent is installed in a Distrobox of the source distro and exported to the host launcher and `PATH` with `distrobox-export` | 3 | ⬜ |
| TR-17 | Config path translation | Paths that differ between distros, such as `/etc/apache2` and `/etc/httpd` | 4 | ⬜ |

### 5.11 Back up and archive (ARC)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| ARC-01 | Single archive | One archive per backup, with every section inside | 0 | ✅ |
| ARC-02 | Versioned format | Manifest with a schema version; newer releases read older archives | 1 | ⬜ |
| ARC-03 | Manifest with hashes | SHA-256, size, mode, owner and original path for every file | 1 | 🟡 one hash over the JSON only |
| ARC-04 | Whole-archive encryption | Argon2id-derived key, authenticated encryption, streaming; covers the manifest as well | 1 | 🟡 keys only |
| ARC-05 | Hidden passphrase entry | No echo, a strength check, optional key file | 0 | ⬜ passphrase is echoed |
| ARC-06 | Section selection | Toggle sections and items; replaces today's "keys only" and "dotfiles only" backups | 1 | ⬜ |
| ARC-07 | zstd compression | Fast, with a good ratio | 1 | ⬜ |
| ARC-08 | Incremental backups | Content-addressed storage; later backups add only what changed | 4 | ⬜ |
| ARC-09 | Resume | An interrupted backup carries on where it stopped | 4 | ⬜ |
| ARC-10 | Consistent reads | Read from a btrfs snapshot when available; re-read files that changed while being read | 3 | ⬜ |
| ARC-11 | Any destination filesystem | ext4, btrfs and xfs natively; exFAT, FAT32 and NTFS with a metadata sidecar for permissions and names | 3 | ⬜ |
| ARC-12 | Verify | `verify` checks every file against the manifest without extracting | 1 | ⬜ |
| ARC-13 | Binary included | Copy the static binary into the backup so restore needs nothing installed first | 2 | ⬜ |
| ARC-14 | Scheduled backups | Optional systemd timer for regular backups ahead of a hop | 4 | ⬜ |

### 5.12 Move (MOV)

| ID | Feature | Detail | Phase |
|---|---|---|---|
| MOV-01 | External drive | Drive picker, mounting through udisks2, free-space check | 2 |
| MOV-02 | Local network transfer | Old and new machines side by side; pairing code; encrypted and resumable | 4 |
| MOV-03 | Remote storage | SSH or SFTP targets and rclone remotes (S3, Google Drive and others) | 4 |
| MOV-04 | Restore from a live session | Run restore from the installer's live USB onto the freshly installed disk (advanced) | 4 |

### 5.13 Restore (RST)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| RST-01 | Pre-flight checks | Disk space, network, target fully updated, same username, archive verified | 2 | ⬜ |
| RST-02 | Ordered apply | Repositories, system packages, Flatpak and Snap, language tools, configs, services, groups | 2 | ⬜ |
| RST-03 | Batched installs | One transaction per package manager; failures reported per package | 0 | 🟡 one command per package, failures hidden |
| RST-04 | Privileges per step | sudo, pkexec or run0 only for the steps that need it, each shown in the plan | 2 | ⬜ |
| RST-05 | Conflict strategy | Keep a copy (default), skip or overwrite, per section or per file | 1 | 🟡 overwrites everything |
| RST-06 | Staging restore | Write everything to a folder for inspection instead of in place | 2 | ⬜ |
| RST-07 | Different username | Rewrite `/home/old` to `/home/new` in text configs, with a preview | 3 | ⬜ |
| RST-08 | Permissions | `~/.ssh` 700 and 600, `~/.gnupg` 700, owners and modes from the manifest | 0 | 🟡 |
| RST-09 | Services | Enable what was enabled before, nothing more | 1 | 🟡 enables every unit found |
| RST-10 | Logged-out restore | Offer to run from a text console so running apps cannot overwrite restored settings | 3 | ⬜ |
| RST-11 | Journal and resume | Every action recorded; an interrupted restore carries on | 2 | ⬜ |
| RST-12 | Undo | `undo` reverses a restore using the journal and the kept copies | 3 | ⬜ |
| RST-13 | Selective restore | Restore only some sections or items, at any time later | 2 | ⬜ |
| RST-14 | Path safety | Refuse archive paths outside the home folder or the system paths the plan allows; never follow symlinks out of bounds | 1 | ⬜ |

### 5.14 Verify and follow-up (VER)

| ID | Feature | Detail | Phase |
|---|---|---|---|
| VER-01 | Health checks | `ssh-add -l`, `gpg -K`, services active, commands on `PATH`, Flatpaks launch | 3 |
| VER-02 | Final report | Done, skipped and needs-you lists, with an exact command for each needs-you item | 2 |
| VER-03 | Before and after diff | Compare the old system's scan (from the archive) with a scan of the new one | 3 |
| VER-04 | Leftover checklist | Items still needing manual action, saved to a file and shown on the next run | 3 |

### 5.15 Export and integrations (EXP)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| EXP-01 | Shell script | A reviewable script of the plan, with a `DRY_RUN` switch | 1 | 🟡 install script without review |
| EXP-02 | JSON and Markdown | Machine-readable plan and a human report | 1 | ⬜ |
| EXP-03 | NixOS and home-manager | Generate modules from the plan | 4 | ⬜ |
| EXP-04 | Ansible | A playbook for packages, files and services | 4 | ⬜ |
| EXP-05 | chezmoi | Write captured dotfiles as a chezmoi source folder; import from an existing chezmoi or yadm repo | 4 | ⬜ |
| EXP-06 | Package lists | Plain per-manager lists for people who only want that | 2 | 🟡 `package.json` |

### 5.16 Interfaces (UI)

| ID | Feature | Detail | Phase | Status |
|---|---|---|---|---|
| UI-01 | Subcommands | `scan`, `plan`, `compare`, `backup`, `verify`, `restore`, `undo`, `export`, `update-db`, `doctor` | 1 | ⬜ |
| UI-02 | TUI | Bubble Tea screens over the same commands: section picker, plan review, progress, report | 2 | 🟡 five-item menu |
| UI-03 | Non-interactive mode | A flag for every prompt, meaningful exit codes | 1 | ⬜ |
| UI-04 | JSON output | `--json` on every read-only command | 1 | ⬜ |
| UI-05 | Config file | `~/.config/sysreplicate/config.toml` for excludes, overrides and defaults | 1 | ⬜ |
| UI-06 | Completions and man page | bash, zsh and fish completions; a man page | 2 | ⬜ |
| UI-07 | Translations | Interface text in several languages | 4 | ⬜ |
| UI-08 | GUI | Optional graphical front end; see [open questions](#13-open-questions) | — | ⬜ |
| UI-09 | `doctor` | Check the environment: required tools present, permissions, distro supported | 2 | ⬜ |

## 6. Distribution support

**Tier 1:** backup, plan and restore tested in CI in both directions against every other Tier 1 family.
**Tier 2:** scan and plan tested in CI; restore best effort.
**Tier 3:** community-maintained.

| Family | Package manager | Distros | Target tier |
|---|---|---|---|
| Debian | apt | Debian, Ubuntu, Linux Mint, Pop!_OS, elementary OS, Zorin OS, KDE neon | 1 |
| Fedora and RHEL | dnf | Fedora, RHEL, CentOS Stream, Rocky Linux, AlmaLinux, Nobara | 1 |
| Arch | pacman and an AUR helper | Arch, Manjaro, EndeavourOS, Garuda, CachyOS | 1 |
| openSUSE | zypper | Tumbleweed, Leap, Slowroll | 1 |
| Fedora Atomic | rpm-ostree and Flatpak | Silverblue, Kinoite, Bazzite, Bluefin, Aurora | 2 |
| openSUSE Atomic | transactional-update and Flatpak | Aeon, Kalpa, MicroOS | 2 |
| NixOS | nix | NixOS, and Nix on any distro | 2 |
| Void | xbps | Void (glibc and musl) | 2 |
| Alpine | apk | Alpine, postmarketOS | 3 |
| Gentoo | portage | Gentoo | 3 |
| Solus | eopkg | Solus | 3 |
| SteamOS | read-only base and Flatpak | SteamOS | 3 |

Architectures: x86_64 first, aarch64 next.

## 7. Architecture

### 7.1 Layout

```text
cmd/sysreplicate/        CLI entry point and subcommands
internal/
  app/                   orchestration: scan, plan, backup, restore
  platform/              distro, session and hardware detection
  pkgmgr/                one file per package manager (apt.go, dnf.go, pacman.go, ...)
  collect/               one file per section (ssh.go, gpg.go, config.go, dconf.go, systemd.go, ...)
  translate/             resolver chain, mapping database access, user overrides
  plan/                  plan model, saving and loading, executor, journal, undo
  archive/               format, manifest, encryption, verify
  transport/             drive, local network, remote storage
  tui/                   Bubble Tea screens
data/mappings/           curated exceptions (input to the database build)
tools/mapdb/             offline builder for the mapping database
testdata/                recorded command output per distro and version
```

### 7.2 Core interfaces

```go
type PackageManager interface {
	Name() string
	Detect() bool
	ListExplicit(ctx context.Context) ([]Package, error)
	ListRepos(ctx context.Context) ([]Repo, error)
	Available(ctx context.Context, names []string) (map[string]bool, error)
	InstallActions(pkgs []Package) []plan.Action
	EnableRepoActions(repos []Repo) []plan.Action
}

type Collector interface {
	Name() string
	Sensitive() bool
	Scan(ctx context.Context) (Inventory, error)
	Capture(ctx context.Context, inv Inventory, w archive.Writer) error
	Plan(ctx context.Context, inv Inventory, target platform.Target) ([]plan.Action, error)
	Verify(ctx context.Context, inv Inventory) ([]Check, error)
}
```

Supporting a new distro family means adding one `pkgmgr` file and its test fixtures. Adding a backup section means adding one `collect` file.

### 7.3 The plan

Planning and restoring share one model: a list of `Action` values. Each action has a kind (install packages, write a file, enable a service, add a group, run a command), its inputs, a status, a confidence level, whether it needs root, and how to undo it.

The TUI review screen, dry run, script export, NixOS export, journal and undo all read the same list. Commands run with argument lists, never by building shell strings, so a package name inside an archive can never become a command.

### 7.4 Archive format v2

```text
sysreplicate-<user>/
  header.json          format version, KDF parameters and salt (the only clear-text file)
  manifest.enc         sections, and for each file: hash, size, mode, owner, original path
  objects/             content-addressed, zstd-compressed, encrypted file blobs
  sysreplicate         static binary (optional)
  README.txt           how to restore, in plain words
```

The native format is a folder, which makes incremental backups and resume possible. `backup --single-file` writes the same layout as one tar file for people who prefer that.

### 7.5 Mapping database pipeline

A weekly CI job:

1. Downloads the Repology database dump.
2. Extracts, for each project, the binary package names in every supported repository.
3. Merges AppStream component IDs and the curated exceptions in `data/mappings/`.
4. Writes a compact read-only index and publishes it as a release asset.

The binary embeds a snapshot, and `sysreplicate update-db` fetches a newer one. The tool never calls the Repology API at runtime.

### 7.6 Privileges

The binary runs as the user. Steps that need root go through one helper (sudo, pkexec or run0) with exactly the command listed in the plan. Scanning avoids root-only paths where a user-level command exists (`crontab -l` instead of reading `/var/spool/cron`). Opt-in sections that need root to read, such as NetworkManager connections, use the same helper and say so in the scan report.

### 7.7 Errors and logs

Each run writes a structured log to `~/.local/state/sysreplicate/`. Every failure appears in the final report. Exit codes distinguish success, partial success and failure.

## 8. Security and privacy

| Threat | Answer |
|---|---|
| Lost or stolen backup drive | The whole archive is encrypted; credential sections are never written in clear text |
| Tampered archive | Authenticated encryption over the manifest and every object; any change fails `verify` and restore |
| Command injection through archive contents | No shell strings; argument lists only; package names checked against each manager's naming rules |
| Path traversal on restore | Paths normalised and limited to the home folder and plan-approved system paths; symlinks never followed out of bounds |
| Someone watching the screen | Hidden passphrase entry |
| Weak passphrase | Strength check, tuned Argon2id cost, optional key file |
| Credentials spreading by accident | Sensitive items off by default and clearly marked; suggest regenerating machine-bound keys |
| Tracking | No telemetry. Network use only for package installs, `update-db` and transports the user picked |

## 9. Quality and testing

- **Parser tests:** every package-manager parser tested against recorded output in `testdata/`, one folder per distro and version.
- **Container matrix:** backup in each Tier 1 distro image, plan and restore in every other Tier 1 image. The results produce the migration score.
- **Real-world fixtures:** anonymised scans (package lists, never files) contributed by users, to measure mapping coverage.
- **VM tests:** GNOME and KDE sections tested in virtual machines before each release.
- **Fuzz tests:** archive reading and path handling.
- **Releases:** static binaries for x86_64 and aarch64 with signed checksums; packages in the AUR, COPR, a PPA or OBS, and nixpkgs; reproducible builds.

## 10. Where we stand and how we differ

### 10.1 Today (December 2026)

- A five-option terminal menu: full backup, restore, packages only, keys only, dotfiles only.
- SSH and GPG keys encrypted with an Argon2id-derived key and AES-GCM.
- Detection of 9 distro families from os-release.
- Arch package capture works. The other package commands, restore targeting the source distro, automation backup, `~/.config`, the GPG public keyring and plain-text secrets are known problems, listed in Phase 0.
- Unit and integration tests, and CI that runs them along with build, vet, lint and govulncheck, were added in December 2026.

### 10.2 Other tools

| Tool | Good at | What SysReplicate adds |
|---|---|---|
| chezmoi, yadm, dotbot, GNU Stow | Dotfiles across machines | Packages, system config and translation; we export to chezmoi instead of competing |
| home-manager and NixOS | Declarative, reproducible setups | A way in: generate Nix config from an existing imperative system |
| Timeshift | Rolling back the same install | Moving to a different install or distro |
| SaveDesktop, konsave | Desktop look and feel | Everything else, across distros |
| aconfmgr, decman | Arch system state | The same idea for every family |
| Aptik, Linux Mint Backup Tool | Same-distro reinstalls | Any family to any family |
| migr, DistroNomad, DistroHopper, EasyDistroHopping | Distro migration (all new in 2026) | Mapping at scale, target comparison, container fallback, system translation, undo, one static binary |

## 11. Roadmap

### Phase 0: make what exists correct

Small, independent fixes. No design decisions needed.

| Fix | Feature IDs | Where |
|---|---|---|
| Record `VERSION_ID` and `VARIANT_ID` with the distro | SYS-01 | `internal/platform/distro.go` |
| Build the install plan for the target distro, not the source | TR-01 | `internal/core/backup/restore.go` |
| Rewrite the apt, dnf, zypper, xbps, apk, portage and nix package commands to list chosen packages by name only | PKG-01, PKG-14 | `internal/domain/constants.go` |
| Batch installs, pass names as arguments, report failures | RST-03 | `internal/core/generator/scripts.go` |
| Skip `*.wants` duplicates; unpack automation files on restore; use `crontab -l` | ETC-01, ETC-05 | `internal/core/automation/` |
| Walk `~/.config` with a default exclude list | CFG-02 | `internal/core/backup/dotfile_scanner.go` |
| Back up all of `~/.ssh` instead of matching file names | SEC-01 | `internal/core/backup/search.go` |
| Export GPG keys with `gpg` instead of copying files | SEC-02 | `internal/core/backup/` |
| Set `~/.ssh` and `~/.gnupg` permissions correctly on restore | RST-08 | `internal/core/backup/restore.go` |
| Hide the passphrase while typing | ARC-05 | `internal/ui/backup_integration.go` |
| Stop storing file contents inside the JSON; make shell history and `.npmrc` opt-in | CFG-07 | `internal/core/backup/unified_backup.go` |
| Handle a missing `yay` on plain Arch (build it from the AUR or skip with a message) | PKG-02 | `internal/core/generator/scripts.go` |
| Stop the generated script from aborting on the first unguarded failure under `set -e` | — | `internal/core/generator/scripts.go`, `internal/core/automation/restore.go` |
| Check the passphrase before touching any file, and report real counts | — | `internal/core/backup/restore.go` |
| Reject `..` and absolute paths in archive entries | — | `internal/core/backup/restore.go` |
| Create `dist/` for keys-only backups; don't print an error when the user quits; fix the restore banner's date format | — | `internal/ui/`, `internal/core/backup/` |
| Leave Flatpak and snapd out of the install script when the old system didn't use them | — | `internal/platform/packages.go`, `internal/core/generator/scripts.go` |
| Skip masked units (symlinks to `/dev/null`) when collecting custom units | ETC-01 | `internal/core/automation/automation.go` |
| Read package lists from stdout only, and fail when a fetch command fails | — | `internal/platform/packages.go` |
| Stop the Debian fetch command from writing fixed files in `/tmp` | PKG-01 | `internal/domain/constants.go` |
| Enable timers by their full unit name | ETC-01 | `internal/core/automation/restore.go` |
| Give each backed-up key a unique ID | — | `internal/core/backup/key.go`, `unified_backup.go` |
| Tests for each package parser against recorded output (distro detection, encryption, backup, restore and script generation are already covered) | — | `internal/platform/` |

Already in place and kept as they are: ARC-01, CFG-01, SEC-06.

**Done when:** a backup on Arch restores on Manjaro and EndeavourOS with the right packages, configs, keys and custom services, and the tests run in CI.

### Phase 1: foundation

SYS-02, SYS-06, CFG-08, ETC-02, ETC-03, PLN-01, PLN-02, ARC-02, ARC-03, ARC-04, ARC-06, ARC-07, ARC-12, RST-05, RST-09, RST-14, EXP-01, EXP-02, UI-01, UI-03, UI-04, UI-05, plus the `pkgmgr`/`collect`/`plan` packages from [§7](#7-architecture) and the container CI matrix.

**Done when:** subcommands replace the menu, archive v2 is the only format, and CI backs up in an Arch container and plans in Fedora, Debian and openSUSE containers.

### Phase 2: coverage

SYS-03 to SYS-05, PKG-03 to PKG-13, CFG-03 to CFG-06, CFG-09, DSK-01, DSK-02, DSK-04 to DSK-06, SEC-03 to SEC-05, ETC-04, ETC-07 to ETC-09, ETC-11, DATA-01 to DATA-03, PLN-06, ARC-13, MOV-01, RST-01, RST-02, RST-04, RST-06, RST-11, RST-13, VER-02, EXP-06, UI-02, UI-06, UI-09.

**Done when:** a same-family hop (Arch to Manjaro, Fedora to Fedora, Ubuntu to Debian) brings back apps, configs, desktop settings, keys and services, with nothing left to do beyond what the final report lists.

### Phase 3: pull ahead

TR-02 to TR-06, TR-08 to TR-12, TR-14, TR-16, PLN-03 to PLN-05, DSK-03, DSK-07, SEC-07, ETC-06, ETC-10, ETC-12, CTR-01 to CTR-04, ARC-10, ARC-11, RST-07, RST-10, RST-12, VER-01, VER-03, VER-04.

**Done when:** cross-family hops between all Tier 1 families reach the agreed migration score in CI (proposed: 90%), and `compare` gives sensible rankings on real-world fixtures.

### Phase 4: polish and reach

TR-07, TR-13, TR-15, TR-17, PLN-07, PLN-08, ARC-08, ARC-09, ARC-14, MOV-02 to MOV-04, ETC-13, EXP-03 to EXP-05, UI-07.

**Done when:** every Tier 1 and Tier 2 pair is covered in CI, declarative exports work, and the README can honestly say SysReplicate is the only tool you need to hop distros.

## 12. Non-goals

- Disk images or block-level cloning.
- A general backup product with years of file history for disaster recovery. Incremental backups exist to make hopping easy, not to replace Borg or restic.
- macOS, Windows or BSD.
- Managing many machines at once.
- Converting one app's config into another app's format (i3 to Sway, Bash to Fish). We point out equivalents; we do not rewrite configs.

## 13. Open questions

| # | Question | Notes |
|---|---|---|
| 1 | Which license? | The repo has no LICENSE file. Distros cannot package it and contributors have no terms until this is settled. |
| 2 | Do we build a GUI? | A GUI reaches newcomers on Mint and Ubuntu but doubles the interface work. The TUI comes first either way. |
| 3 | How is the mapping database stored? | SQLite or a custom index; embedded or downloaded; how much binary size we accept. |
| 4 | Which privilege helper? | sudo, pkexec or run0, and what happens on systems where none is set up. |
| 5 | Folder or single file by default? | The folder format allows incremental backups and resume; a single file is easier to carry. |
| 6 | How do community mappings arrive? | Pull requests only, or a `report-mapping` command that opens a pre-filled issue. |
| 7 | What migration score do we promise? | 90% for cross-family hops by Phase 3 is a proposal, to be checked once the score exists. |
| 8 | How far do we go for non-systemd distros? | runit and OpenRC conversion is real work for a small audience. |
| 9 | Keep the name `sysreplicate` for the command? | It is long to type; a short alias could ship alongside it. |
| 10 | How do we collect real-world scans? | They must be opt-in and anonymised, and contain package lists only. |

## 14. Glossary

| Term | Meaning here |
|---|---|
| Family | A group of distros sharing a package manager (Debian, Arch, Fedora and so on) |
| Hop | Moving your setup from one installed system to another |
| Plan | The list of actions needed to bring an archive onto a target system |
| Action | One step in a plan: install, write, enable, add to group, run |
| Migration score | Share of deliberately set-up items that work on the target after one restore |
| Mapping database | Offline table of package names across distros, built from Repology and curated data |
| Resolver chain | The ordered list of methods used to place each package on the target |
| Collector | Code that scans, captures, plans and verifies one section, such as SSH or dconf |
| Tier | How thoroughly a distro family is tested |
| Container fallback | Running a package that has no equivalent inside a Distrobox of the old distro |
