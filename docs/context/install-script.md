# Install script

| Field | Value |
|---|---|
| Feature IDs | RST-03, PKG-02 (setting up yay), EXP-01 (the script itself) |
| Status | Partial |
| Code | `internal/core/generator/scripts.go`: `GenerateInstallScript`, `scriptHeader`, `failureSummary`, `writePackages`, `packageNames`, `looksLikeOption`, `writeInstall`, `writeManagerSection`, `writeSetup`, `writeAUR`, `isYay`, `yayManager`, `yaySetup`, `writeFlatpak`, `groupByRemote`, `writeSnap`, `archSnapdSetup`, `SkippedAURPackages`; `internal/platform/packages.go`: `FetchPackages` (see [`package-lists.md`](package-lists.md)); `internal/util/shell.go`: `ShellQuote`; `internal/domain/constants.go`: the install commands |
| Introduced in | Before this file existed; reworked in #44 |
| Last updated | 2026-12-29 |

## Summary

Restore (menu 2) writes `dist/restored_packages_install.sh`, and menu 3 writes `dist/setup.sh`. The script reinstalls the packages recorded at backup time, with the package manager of the system it is built for: the official packages, AUR packages through yay, Flatpak apps and snaps. After restore it also brings back services and cron. The user runs it as themselves, and it calls `sudo` where needed. It keeps going when a step fails, ends with the list of packages that didn't install, and then exits with status 1.

## Scope

**In scope**
- The official, AUR, Flatpak and Snap sections, in that order.
- Setting up yay, Flatpak or snapd when the script needs one that's missing, and skipping that source's packages when it can't.
- Installing each source in one batch, retrying one package at a time, and listing the packages that still failed.
- Quoting every package name and remote, and leaving out values a command would read as options.
- Running with `sh` as well as bash.

**Out of scope**
- The services and cron section: [`automation.md`](automation.md).
- Which packages are listed at backup time: [`package-lists.md`](package-lists.md).
- Which family the script is built for: [`distro-detection.md`](distro-detection.md).
- Translating package names between families (TR-02 to TR-06).
- Flatpak remotes, user installs and permission overrides (PKG-05); snap channels and classic confinement (PKG-06); repositories (PKG-03).
- Reviewing the plan before it runs (EXP-01, PLN-01).

## How it works

1. `GenerateInstallScript` creates the script file and builds the whole script in memory. If there are services or cron files, it writes them beside the script (see [`automation.md`](automation.md)), then writes the script in one go. If any of this fails, it deletes the half-written script.
2. The header (`scriptHeader`) is `#!/bin/bash`, a banner, an empty `failed` string and the `add_failed` function, which appends one line per package to it. The script is POSIX sh and has no `set -e`.
3. `writePackages` picks the family's install command (`officialInstallCmd`). Restore passes the family of the system being restored on, and menu 3 the current system's. For an unknown family it prints a message and leaves out every package section. `packageNames` trims names and drops blank ones and ones that start with `-` (`looksLikeOption`). A source with no names left is left out.
4. Each section installs its names through `writeInstall`. A single name becomes `cmd 'name' || add_failed 'name'`. Two or more become the positional parameters (`set -- 'a' 'b'`): one call installs them all, and if it fails, the script prints "Installing them one at a time..." and tries each name on its own, passing failures to `add_failed`.
5. The AUR, Flatpak and Snap sections go through `writeManagerSection`. If the manager's command is missing, the script runs its setup lines. If the command is still missing after that, it prints "Skipped … packages" and passes every name in the section to `add_failed`. Otherwise it installs.
   - **AUR:** on a family other than `arch`, the section is replaced by "Skipped AUR packages: the AUR is only for Arch-based distros." and the names go on the failed list, except yay's own builds and, when there are snaps, snapd (`SkippedAURPackages`). When run as root, the script skips this section and lists the packages. Otherwise `yaySetup` tries `pacman -S yay` first. If that fails, it builds `yay-bin` from the AUR: it installs `git` and `base-devel`, clones into a `mktemp -d` folder, runs `makepkg -si` there, and removes the folder afterwards. yay's own packages (`yay`, `yay-bin`, `yay-git`) are left out of the install (`isYay`).
   - **Flatpak:** the family command installs `flatpak`. `groupByRemote` splits each `remote<TAB>app` entry from `flatpak list`, and each remote gets one batch.
   - **Snap:** the family command installs `snapd`. On Arch, `archSnapdSetup` tries `pacman -S snapd` first, since Manjaro's repos carry it, then installs it with yay. It sets yay up first with `yaySetup` when there was no AUR section; after one, yay is either there or couldn't be set up, so it isn't tried again. As root, the yay step is skipped with a message. Whenever `snap` is there, the script enables `snapd.socket` and waits for snapd to finish seeding before installing snaps.
6. After restore, the services and cron commands follow.
7. The script ends with `failureSummary`: when `failed` isn't empty, it prints the list and exits with 1.

`FetchPackages` records Flatpak and Snap lists only when the tool is installed. Any source whose command prints no names is left out of the map.

## Design decisions

### D1. No `set -e`; every step handles its own failure

- **Decision:** the script has no `set -e`. Each install records its failures with `add_failed`, and each manager setup is followed by a check that the command exists.
- **Why:** under `set -e`, one unguarded line (snapd on Arch, `pacman -S yay`) stopped everything after it, including services and cron. Without it, a forgotten guard means one failed line rather than a dead script.
- **Alternatives considered:** keeping `set -e` with `|| true` on every line. That is what failed before, and `|| true` throws away the failure we want to report. A `trap ... ERR`: more machinery to read, with the same need to guard every line.

### D2. One batch per source, then one package at a time

- **Decision:** install all of a source's names in one call. If that call fails, retry each name on its own. A single name isn't retried.
- **Why:** one transaction resolves dependencies once and is far faster than hundreds of calls. pacman, apt and dnf refuse the whole transaction over one unknown or renamed package, and that is common after a distro hop, so the retry keeps the rest. A single failed AUR build would take just as long a second time, so it isn't retried.
- **Alternatives considered:** one call per package, as the script used to do: slow, and it reinstalled packages that were already there. Checking each name with the manager's query command first: that needs per-family code, which belongs to the Phase 1 `PackageManager` interface.

### D3. List what failed and exit with 1

- **Decision:** names that didn't install are collected by `add_failed`, printed at the end, and the script exits with 1 if there are any.
- **Why:** the user needs to know what to install by hand, and the exit status lets anything that runs the script tell that something was missed.
- **Alternatives considered:** always exiting 0, which hides failures in hundreds of lines of package-manager output; stopping at the first failure, which is the old behaviour.

### D4. yay from the repos first, then `yay-bin` from the AUR; skip as root

- **Decision:** try `pacman -S yay`. If that fails, build `yay-bin` with `makepkg -si`. Leave yay's own packages out of the AUR install. When the script runs as root, skip AUR packages and list them.
- **Why:** Manjaro, EndeavourOS and other Arch-based distros carry yay in their repos, signed and maintained, but plain Arch doesn't. `yay-bin` is the prebuilt release, so the build doesn't download a Go toolchain. The old system's AUR list often holds `yay` itself, and installing it again with yay would conflict with the build already there (`yay` and `yay-bin` conflict), failing the whole batch. `makepkg` and yay both refuse to run as root.
- **Alternatives considered:** always building from the AUR, which ignores the repo package on derivatives. The `yay` source package, which needs Go and is slower. Only skipping AUR packages, which leaves every one of them to the user even though building yay usually works.

### D5. snapd on Arch comes from the AUR through yay

- **Decision:** on Arch, the script tries `pacman -S snapd`, then `yay -S --needed --noconfirm snapd`, after setting yay up the same way the AUR section does if there was no AUR section. As root, the yay step is skipped. Whenever `snap` is there, the script starts snapd before installing snaps, not only right after installing snapd itself.
- **Why:** snapd isn't in Arch's official repos, so `pacman -S snapd` alone failed on plain Arch, while Manjaro carries it, signed and maintained, as it does yay. Without AUR packages nothing set yay up, so the snaps were skipped: on every restore from another family onto Arch, and whenever snapd came from Manjaro's repos and the new system is plain Arch. makepkg refuses to run as root. Someone who used snaps on Arch usually has snapd in their AUR list too, and the AUR section runs first, so snapd is often already there when the Snap section starts. Installing it doesn't start it on Arch, and `snap install` can't reach a snapd that isn't running. Enabling the socket and waiting for seeding do nothing when snapd is already up.

### D6. Flatpak and Snap are left out when the old system didn't use them

- **Decision:** `FetchPackages` adds the Flatpak and Snap commands only when the tool is installed, and leaves out any source with no names. The script also drops blank names and skips empty sections.
- **Why:** both used to be recorded as `[""]`, so every script installed Flatpak and snapd. Skipping blank names in the script also covers archives made before this change.

### D7. Sections in a fixed order: official, AUR, Flatpak, Snap

- **Decision:** `writePackages` writes the sections in that order instead of looping over the packages map.
- **Why:** AUR packages and the yay build depend on repo packages (`base-devel`), and snapd on Arch needs yay. Map order also changed between runs, so the same backup gave a different script every time.

### D8. `--needed` for pacman and yay

- **Decision:** `ArchInstallCmd` and `AURInstallCmd` pass `--needed`.
- **Why:** a fresh install already has `base`, the kernel and more. Without `--needed`, the batch reinstalls all of them. It also keeps the one-at-a-time retry cheap when part of a yay batch went in before a failure.

### D9. One Flatpak batch per remote

- **Decision:** group apps by the remote they came from, keeping the order remotes first appear in. An entry without a remote installs from any remote.
- **Why:** `flatpak install` takes a single remote per call.

### D10. Every name and remote is quoted with `util.ShellQuote`

- **Decision:** values from the archive go into the script single-quoted. The commands themselves are constants. Names, remotes and app IDs that start with `-` are left out.
- **Why:** these lines run with `sudo`, and the archive isn't authenticated (AGENTS.md §6.6). Quoting keeps the shell from running anything inside a name, but `apt-get` would still read `-oDPkg::Pre-Invoke::=…` as an option that runs a command as root. No real package, snap, app ID or remote starts with `-`. `ShellQuote` moved from the automation package to `internal/util` so both parts of the script use the same one.

### D11. POSIX sh, not bash arrays

- **Decision:** the failed list is a string that `add_failed` appends lines to, and a batch's names are the positional parameters (`set --`). The script keeps its `#!/bin/bash` line.
- **Why:** people run the script with `sh`, which is dash on Debian and Ubuntu and BusyBox ash on Alpine, where bash isn't installed by default. The services and cron section already relied on that (`id -u` instead of `$EUID`, see `automation.md`).
- **Alternatives considered:** bash arrays plus a line that re-runs the script with bash. Simpler arrays, but it needs bash, which Alpine doesn't have.

## Trade-offs

| We chose | We gave up | Why that's acceptable for now |
|---|---|---|
| Batch, then one at a time | A failed batch costs a second pass, one call per package | Most batches succeed; when one doesn't, the alternative is losing every package in it |
| Building yay from the AUR | Needs network access, `git` and `base-devel`, and runs a PKGBUILD from the AUR | Without yay, no AUR package installs at all; this is what a user would do by hand |
| Exit 1 when anything failed | A run that restored almost everything still reports failure | The list says exactly what's missing |
| Skipping AUR packages as root | `sudo ./script` installs no AUR packages | yay refuses root anyway; the message says how to run it |

## Intentional limitations (not bugs)

- The retry runs after any failed batch, including one caused by a wrong `sudo` password or no network. Every package is then tried on its own and listed.
- Flatpak apps install system-wide with `sudo`, from the remote they came from. The remote must already exist on the new system: Arch's `flatpak` package adds Flathub, but Debian's doesn't (PKG-05).
- Snaps install without their channel or `--classic`, so classic snaps fail and are listed (PKG-06).
- The snapd setup enables `snapd.socket`, which assumes systemd.
- An unknown family leaves out every package section, Flatpak and Snap included, because there is no command to install `flatpak` or `snapd`.
- Failures in the services and cron steps aren't added to the list. Those commands print their own errors.
- On Arch, the script run as root can't build snapd, so snaps are skipped and listed unless snapd is already there or in the repos, as on Manjaro.
- On a family other than Arch, AUR packages are listed as not installed, even ones that exist in the new family's repos under the same name.
- Interrupting the script during the yay build leaves the build folder in `$TMPDIR`.

## Left for later

| Item | Why not now | VISION ID / where it would go |
|---|---|---|
| Add Flatpak remotes, user installs and overrides | Needs the remotes recorded at backup | PKG-05 |
| Snap channels and `--classic` | Needs them recorded at backup | PKG-06 |
| Show the plan and a dry run before anything runs | Part of the plan engine | EXP-01, PLN-01 |
| One `PackageManager` per family, with name checks before installing | Phase 1 architecture | VISION §7 |
| Repositories first, privileges per step, pre-flight checks | Phase 2 | RST-02, RST-04, RST-01 |

## Known issues

- On NixOS, official packages install as `nixpkgs.<name>`, but NixOS's default channel is named `nixos`, the recorded names aren't always attribute names (`bash-interactive` is `bashInteractive`; see [`package-lists.md`](package-lists.md)), and the Flatpak and snapd setup lines use bare names. This predates this file; the NixOS package handling is replaced in Phase 1.

## Edge cases handled

- Empty lists or blank names: the section is left out, so no manager gets set up for nothing.
- A manager that's missing and can't be installed: its section is skipped with a message and its packages are listed.
- Run as root: AUR packages are skipped and listed; the user crontab is skipped too (see `automation.md`).
- One bad name in a batch: the other packages install one at a time.
- A single package: tried once, not retried.
- Names with spaces, quotes, `;`, `|` or `$(...)`: passed as one argument, never run.
- Names, remotes or app IDs that start with `-`: left out, so they can't act as options.
- yay's own package in the AUR list: left out of the install; if that was the only AUR package, the section just sets yay up.
- snapd installed by the official or AUR section: started before the snaps install.
- snapd needed on Arch: from the repos where they carry it; otherwise yay is set up first when there were no AUR packages, and isn't tried a second time when the AUR section couldn't set it up.
- AUR packages restored on another family: listed, and yay is never set up. yay's own builds aren't listed, nor snapd when the Snap section installs it.
- The script run with `sh` (dash, BusyBox ash): works, because the script is POSIX sh.
- A yay build that fails part-way, or a `mktemp` that fails: the build folder is removed (or never made), and the AUR packages are listed.
- A Flatpak entry without a remote: installed from any remote.
- An unknown family: packages are skipped with a message, and services and cron are still restored.
- A script that can't be fully written, or whose automation files can't be written: no script is left behind.

## Data format and compatibility

- In `unified_backup.json` (and `package.json` from menu 3), a source with no packages is now left out of `packages`: Flatpak and Snap when the tool is missing, and AUR when there are no foreign packages. Older archives with `[""]` still restore, because the script ignores blank names.
- The script is generated again on every restore and isn't stored in the archive.

## Security and privacy

- The script runs `sudo` lines. Every value from the archive is single-quoted, and the commands are constants.
- Building yay downloads the `yay-bin` PKGBUILD from aur.archlinux.org and runs it with `makepkg` as the user, never as root. This is the same trust as installing yay by hand.
- The build folder comes from `mktemp -d` in `$TMPDIR` and is removed afterwards.

## Testing

- `internal/core/generator/scripts_test.go`: every section's exact lines, the section order, empty lists and blank names, names that look like options, Flatpak remotes, the yay setup and leaving yay out, snapd on Arch from the repos, then the AUR with the yay setup before it unless an AUR section came first, `SkippedAURPackages` and the AUR packages listed off Arch, the failure summary.
- `internal/core/generator/scripts_integration_test.go`: runs the generated script under bash with fake `sudo`, `pacman`, `yay`, `flatpak`, `snap`, `git` and `makepkg`. It covers setting up each manager (the fake installer drops the manager into `PATH`), snapd from the repos (Manjaro) or the AUR, yay set up for snapd on Arch and not tried twice, snapd installed with the AUR packages, snapd as root, AUR packages listed off Arch without snapd, building yay from the AUR or failing to clone or build it, batch retries, skipped managers, running as root, quoting, the failure list and exit status, and that `$TMPDIR` is left empty. `TestIntegrationInstallScriptRunsWithSh` runs the script with dash or BusyBox sh where one is installed; CI's Ubuntu runners have dash.
- `internal/platform/packages_integration_test.go`: Flatpak and Snap are left out when missing, and empty output gives no list.
- `internal/core/backup/backup_integration_test.go`: the script restore writes after a full backup, on the same family, another family and an unknown one. `internal/ui/ui_integration_test.go`: the script menu 2 writes.
- By hand: restore in a disposable Arch VM or container (`podman run --rm -it archlinux`), add a user with `sudo`, then run the script as that user, once with yay missing and once as root.

## Changelog

| Date | PR | Change |
|---|---|---|
| 2026-12-27 | #44 | Context file written. Sections in a fixed order; no `set -e`; Flatpak, snapd and yay set up when missing or skipped and listed; yay from the repos or built from the AUR, skipped as root; snapd from the AUR on Arch; one batch per source with a one-at-a-time retry; failure list and exit 1; quoted names, without ones that look like options; POSIX sh; snapd started whenever snap is there; yay's own package left out of the AUR install; `--needed`; Flatpak and Snap left out when unused |
| 2026-12-28 | #45 | Package lists now have their own file, [`package-lists.md`](package-lists.md); removed the known issue and left-for-later row about wrong lists on other families |
| 2026-12-29 | #46 | The script is built for the family of the system being restored on (see [`distro-detection.md`](distro-detection.md)); AUR packages are listed instead of installed off Arch, without yay's builds or, when there are snaps, snapd; on Arch, snapd comes from the repos when they carry it, or else through yay, set up for it when there were no AUR packages, and skipped as root; removed the known issue, limitation and left-for-later row about the old system's package manager |
