# Package lists

| Field | Value |
|---|---|
| Feature IDs | PKG-01, PKG-14, PKG-02 (the AUR list), PKG-05 and PKG-06 (Flatpak and snap names) |
| Status | Partial |
| Code | `internal/platform/packages.go`: `FetchPackages`, `nativeListers`, `commandOutput`, `commandLines`; `internal/platform/package_managers.go`: one lister per package manager and its parser; `internal/domain/constants.go`: `ZyppAutoInstalledPath`, `ApkWorldPath`, `PortageWorldPath` |
| Introduced in | Before this file existed; reworked in #45 |
| Last updated | 2026-12-28 |

## Summary

A full backup (menu 1) and menu 3 record the packages the user chose, by name, using the old system's own package manager, plus Flatpak apps and snaps when those tools are installed. Dependencies and versions are left out, so the install script asks the new system only for what the user wanted and lets its package manager pull in the rest. A list that can't be read is reported as a warning and left out; the rest of the backup goes on.

## Scope

**In scope**
- The packages the user chose, for each of the nine families.
- AUR and other foreign packages on Arch, as their own list.
- Flatpak app IDs with their remote, and snap names.
- Reporting a list that couldn't be read, without recording the command's error output.

**Out of scope**
- Installing the packages: [`install-script.md`](install-script.md).
- Translating names between families (TR-02 to TR-06).
- Repositories, PPAs and COPRs (PKG-03); package-manager settings (PKG-04).
- Flatpak remotes, user installs and overrides (PKG-05); snap channels and `--classic` (PKG-06).
- Locally installed `.deb` and `.rpm` files (PKG-02); language tools such as pipx or `cargo install` (PKG-08).
- NixOS system packages declared in `configuration.nix`.

## How it works

1. `FetchPackages(baseDistro)` asks `nativeListers` for the family's listers. An unknown family gets none, and the error says so; Flatpak and snaps are still listed.
2. It adds the Flatpak and snap listers when `flatpak` and `snap` are on `PATH`.
3. It runs each lister in key order. Commands run through `commandOutput`: `exec.Command` with fixed arguments, no shell and `LC_ALL=C`, reading stdout only. When a command fails, the error names the command and adds the last line it printed on stderr. That source is left out of the map.
4. Names are sorted and duplicates dropped. A source with no names is left out.
5. It returns the map and every failure joined into one error. `CreateUnifiedBackup` and `ui.RunPackageReplication` print each line of that error as `Warning: listing <key>: ...` and carry on.

| Family | Key | Source | Turned into names by |
|---|---|---|---|
| debian | `official_packages` | `apt-mark showmanual` | One name per line |
| arch | `official_packages`, `yay_packages` | `pacman -Qqen`, `pacman -Qqem` | One name per line (`pacmanQuery`) |
| rhel, fedora | `official_packages` | `dnf -q repoquery --userinstalled --disablerepo=* --qf '%{name}\n'` | One name per line; dnf4's blank lines dropped |
| void | `official_packages` | `xbps-query -m` | `name-version_revision` cut at the last dash (`parseXbpsPackages`) |
| opensuse | `official_packages` | `rpm -qa --qf '%{NAME}\n'` minus the names in `/var/lib/zypp/AutoInstalled` | `gpg-pubkey` dropped (`zypperUserInstalled`) |
| alpine | `official_packages` | `/etc/apk/world` | Constraints and `@tags` dropped, `!name` bans skipped (`parseApkWorld`) |
| nixos | `official_packages` | `nix-env -q` | Nix's own name and version split (`nixPackageName`) |
| gentoo | `official_packages` | `/var/lib/portage/world` | `:slot` and `::repo` dropped; names stay `category/name` |
| any | `flatpak_packages` | `flatpak list --app --columns=origin,application` | `remote<TAB>app ID` lines, the form the install script groups by remote |
| any | `snap_packages` | `snap list` | First column under the header line (`parseSnapList`) |

## Design decisions

### D1. Record what the user chose, not everything installed

- **Decision:** each family asks its package manager for the packages installed on purpose, never the full installed list.
- **Why:** dependencies differ between releases and distros, and library names change (`libssl3` became `libssl3t64` on Ubuntu). Installing the old system's whole dependency tree fails on renamed libraries and keeps packages nobody wanted. The new system's package manager resolves dependencies itself.
- **Alternatives considered:** the full list (`rpm -qa`, `apk info`, `xbps-query -l`), which is what most families recorded before: hundreds of libraries, many of which fail. "Leaves" (`pacman -Qqtt`, `dnf leaves`): they miss packages the user installed on purpose that something else also depends on.

### D2. Names only, no versions

- **Decision:** every list holds bare names. Gentoo keeps its `category/name` form, which emerge needs.
- **Why:** an old version is rarely available on the new system, so pinned names failed (Debian recorded `pkg=1.2-3`). Names are also what translation (TR-02) will work from.
- **Alternatives considered:** recording versions next to names for information. Left out to keep the archive format unchanged; a later archive version can add them (ARC-02).

### D3. Run commands directly, read stdout only, and report failures

- **Decision:** no `sh -c` pipelines. A failed command becomes a warning, and its list is left out.
- **Why:** pipelines without `pipefail` hid failures, and `CombinedOutput` recorded messages such as `sh: 1: pacman: not found` or snap's "No snaps are installed yet" as package names. Without a shell, nothing from the system can be read as shell syntax.
- **Alternatives considered:** aborting the backup when a list fails: keys and dotfiles matter more than a package list. Skipping silently, as before: the user never learnt that a list was missing.

### D4. pacman's exit status 1 with nothing listed means an empty list

- **Decision:** when pacman exits 1, prints nothing on stdout and only `warning:` lines on stderr, the list is empty and there is no warning.
- **Why:** pacman exits 1 when a query matches nothing, which is normal for `-Qqem` on a system without AUR packages. Warnings such as an unknown `pacman.conf` setting are printed on every call. Both were checked in an `archlinux` container. Every command runs with `LC_ALL=C`, so pacman's warnings start with `warning:` whatever the user's language.
- **Alternatives considered:** requiring an empty stderr: a harmless config warning would then cause a false warning on every Arch system without AUR packages. Ignoring stderr altogether: a broken pacman would record no packages without a word. Only lines starting with `warning:` pass, so errors still count as failures.

### D5. dnf runs quietly, with the repos disabled and a newline in the format

- **Decision:** `dnf -q repoquery --userinstalled --disablerepo=* --qf '%{name}\n'`.
- **Why:** whether a package was installed by the user is kept in dnf's local history, so no repo metadata is needed. With repos enabled, dnf may try to download metadata, which needs the network and can fail without root. dnf4 prints plugin messages on stdout: on RHEL, a normal user gets "Not root, Subscription Management repositories not updated" before the names, and `-q` removes it without hiding the names. dnf5 doesn't end each line of `--qf` output with a newline and dnf4 does, so the format has one and blank lines are dropped. Checked offline, as a normal user, on Fedora (dnf5), AlmaLinux 9 (dnf4) and Red Hat's UBI 9 image (dnf4 with subscription-manager).
- **Alternatives considered:** `-C` (cache only): fails when the user has no dnf cache. `dnf history userinstalled`: dnf4 only.

### D6. openSUSE: rpm's list minus zypper's AutoInstalled file

- **Decision:** list every RPM package and remove the names zypper recorded as installed automatically.
- **Why:** these are exactly the packages `zypper search` marks `i+`; on a Tumbleweed container the two lists were identical. rpm needs no zypper lock, repo refresh or table parsing.
- **Alternatives considered:** parsing the `i+` rows of `zypper search -i`: a table whose layout and headers depend on the zypper version and locale.

### D7. Alpine and Gentoo: read the world file

- **Decision:** read `/etc/apk/world` and `/var/lib/portage/world` directly.
- **Why:** apk and Portage keep the user's choices in exactly these files, and normal users can read them. No command is needed.
- **Alternatives considered:** `apk info` (everything installed); `qlist -I` (needs portage-utils, and lists everything too).

### D8. NixOS: Nix's own name and version split

- **Decision:** `nix-env -q`, then cut at the first dash followed by something that isn't a letter, which is the rule Nix uses for `pname`.
- **Why:** it gives the names Nix itself shows (`bash-interactive`, `perl5.38.2-Moose`). These aren't always the attribute names `nix-env -iA` needs (see Known issues), but `nix-env` can't print attribute paths for installed packages: `-qP` works only with `--available`.
- **Alternatives considered:** `nix-env -q --json` and its `pname` field: the same rule with more code. `nix profile list`: still an experimental command whose output has changed between versions.

### D9. Lists are sorted, with duplicates dropped

- **Decision:** every list is sorted and deduplicated before it's stored.
- **Why:** rpm and dnf list a package once per installed version (kernels) or architecture. Sorted lists make archives stable between runs and easy to compare.
- **Alternatives considered:** keeping each tool's order: random for rpm, and duplicates would make the install script retry the same name.

### D10. The commands live in `internal/platform`

- **Decision:** the fetch commands moved out of `internal/domain` into `package_managers.go`; only the file paths stay in `domain`.
- **Why:** they are now command arguments run by `platform`, not shell strings written into a script, and each needs its own parser next to it.
- **Alternatives considered:** `[]string` variables in `domain`: mutable globals far from the code that parses their output.

## Trade-offs

| We chose | We gave up | Why that's acceptable for now |
|---|---|---|
| Names only | Versions, repos and slots | Old versions rarely install anyway; repos are PKG-03 |
| A failed list is a warning | A backup can finish without a list | The warning says which list and why; keys and dotfiles still get saved |
| The tools' own idea of "chosen" | A uniform definition across families | Each family's tool is what its users already rely on |
| `LC_ALL=C` for every command | The user's language in the tools' error messages | Warnings must be recognised; package names are ASCII anyway |
| No timeout on the commands | A hung tool (say, snap waiting on snapd) blocks the backup | Rare; the Phase 1 `PackageManager` interface is the place for timeouts |

## Intentional limitations (not bugs)

- Ubuntu images mark most of the base system as installed by hand, so those packages are listed. They're already present on the new system, and the install skips them. Debian's slim image marks nothing, so its list can be empty.
- `yay_packages` holds every foreign package: ones built with any AUR helper or `makepkg`, and ones dropped from the repos. When pacman's sync databases are missing (fresh containers), pacman can't tell what came from the repos, so everything lands in `yay_packages`.
- The snap list includes base and content snaps installed as dependencies (`core22`, `snapd`, `gtk-common-themes`) (PKG-06).
- The Flatpak list has apps only; runtimes come with them. User and system installs are both listed (PKG-05).
- Alpine: `@tag` pins are dropped, so a package pinned to a tagged repository installs from the default ones or fails. Virtual packages made with `apk add -t` are listed and fail on the new system.
- Gentoo: slots are dropped, and sets in `world_sets` aren't read.
- NixOS: only the `nix-env` user profile is read. A profile managed with `nix profile` makes `nix-env` fail, which shows as a warning. System packages in `configuration.nix` aren't listed.
- openSUSE: patterns are listed as their `patterns-*` packages, which install the pattern.
- RHEL 7 and other systems with only yum get a warning that `dnf` wasn't found.

## Left for later

| Item | Why not now | VISION ID / where it would go |
|---|---|---|
| Repositories and their keys | Needs per-family collection and a restore step | PKG-03 |
| Flatpak remotes, user installs, overrides | Needs more than the app list | PKG-05 |
| Snap channels and `--classic`; leaving out dependency snaps | Needs `snap list` columns or `snap info` | PKG-06 |
| Local `.deb` and `.rpm` packages | Need their files or a source | PKG-02 |
| Gentoo sets, NixOS configuration | Belong to config collection for those families | Phase 1 and 2 |
| Timeouts and one interface per package manager | The `switch` in `nativeListers` is the fourth place to edit per family | Phase 1 `PackageManager` |
| Translating names for another family | Needs the mapping engine | TR-02 to TR-06 |

## Known issues

- NixOS names are package names (`bash-interactive`, `git-minimal`, `nss-cacert`), while the install script's `nix-env -iA nixpkgs.<name>` needs attribute names (`bashInteractive`, `gitMinimal`, `cacert`), so many NixOS installs fail. Mapping them needs nixpkgs data; the NixOS handling is replaced in Phase 1.

## Edge cases handled

- The tool is missing: a warning that names the command and says it wasn't found; the list is left out.
- The tool prints warnings on stderr and succeeds: they're ignored.
- The tool fails after printing names: nothing from it is recorded.
- Nothing installed: empty output, pacman's exit status 1, or snap's note on stderr all leave the list out without a warning.
- dnf4's blank lines, and duplicate names from rpm and dnf.
- zypper's `AutoInstalled` file is missing: no package counts as a dependency, so every package except `gpg-pubkey` is listed. If it can't be read, that's a warning.
- A world file is missing or unreadable: a warning, and the list is left out.
- Unknown family: a warning, with Flatpak and snaps still listed.

## Data format and compatibility

The keys and JSON shape of `packages` in `unified_backup.json` and menu 3's `package.json` are unchanged. The values are now bare names, sorted, and only the packages the user chose. Gentoo names are now `category/name` instead of `name-version`. Older archives keep the lists they were made with (Debian's `pkg=version`, full `rpm -qa` names and so on); restoring them works as before, with the same failures. There is no archive version bump.

## Security and privacy

Commands run as the user, with fixed arguments and no shell. Nothing read from the system is passed to a shell. The world files and `AutoInstalled` are readable by every user. Package lists are stored unencrypted in the archive, as before.

## Testing

- `internal/platform/packages_test.go`: the parsers against recorded output (`parseSnapList`, `parseXbpsPackages`, `parseApkWorld`, `nixPackageName`, `onlyWarnings`).
- `internal/platform/packages_integration_test.go`: `FetchPackages` for every family. Fake tools on `PATH` print the fixtures only for the exact arguments and exit 2 on anything else; the file seams (`zyppAutoInstalledFile`, `apkWorldFile`, `portageWorldFile`) point at fixtures. Also covers missing tools, failures after output, pacman's exit status 1, stderr warnings, unknown families, unreadable records, sorting and duplicates.
- `internal/core/backup/backup_integration_test.go`: a full backup prints a warning for a list that failed and still finishes.
- Fixtures in `internal/platform/testdata/packages/` were recorded on 2026-12-28 in containers, offline and as a normal user: `apt-mark-showmanual` (`ubuntu`, with vim and curl), `dnf5-repoquery-userinstalled` (`fedora`, with vim-enhanced and tmux), `dnf4-repoquery-userinstalled` (`almalinux:9`, same), `xbps-query-m` (`void-glibc`, with vim and tmux), `nix-env-q` (`nixos/nix`), `rpm-qa-name` and `zypp-AutoInstalled` (`opensuse/tumbleweed`, with vim and tmux), and `apk-world` (`alpine`, with vim, tmux and `curl>8`). `snap-list` and `portage-world` follow the tools' documented formats, since neither snapd nor a useful Gentoo world file runs in a plain container.
- By hand: build a small program that prints `platform.FetchPackages(<family>)` with `CGO_ENABLED=0`, mount it into a container of that family, and run it as a normal user.

## Changelog

| Date | PR | Change |
|---|---|---|
| 2026-12-28 | #45 | File created. Every family lists the packages the user chose, by name; commands run without a shell, read stdout only, and a failed list is a warning; lists are sorted and deduplicated |
