# Automation backup and restore

| Field | Value |
|---|---|
| Feature IDs | ETC-01, ETC-05 |
| Status | Partial |
| Code | `internal/core/automation/scanner.go`: `detectSystemDUnits`, `enabledUnits`, `isSnapUnit`, `detectCronjobs`, `readUserCrontab`; `automation.go`: `DetectAutomation`, `isCustomSystemDUnit`, `linkTarget`, `readFileContent`; `backup.go`: `BackupAutomation`, `ValidateAutomationData`; `restore.go`: `GenerateRestorationCommands`, `WriteRestoreFiles`, `unitFile`, `cronFile`, `restoreMode`; `internal/core/generator/scripts.go`: `GenerateInstallScript`; `internal/core/backup/unified_backup.go`: `backupAutomation` |
| Introduced in | Before this file existed; reworked in #39 |
| Last updated | 2027-01-02 |

## Summary

The full backup (menu 1) saves the systemd units the user wrote, which of them were enabled, the user's crontab and the system cron files. Restore (menu 2) writes those files into `dist/automation/` beside the install script. The script copies them into place with `sudo`, enables the units that were enabled, and installs the user's crontab.

## Scope

**In scope**
- `.service`, `.timer` and `.target` files at the top of `/etc/systemd/system` that are regular files, or links to files outside the package folders and the Nix store, and that snapd didn't write.
- Whether each of those units was enabled, read from the links `systemctl enable` makes.
- The user's crontab (`crontab -l`), `/etc/crontab` and every file in `/etc/cron.d` with at least one line that isn't blank or a comment.
- Each file's permission bits.

**Out of scope**
- Drop-in overrides such as `ollama.service.d/override.conf`, for any unit (ETC-02).
- Enabled and masked state of package-provided units, restoring masks, and enabled template instances (ETC-03).
- Enabling systemd user units (ETC-04). Their files in `~/.config/systemd/user` come back with the dotfiles, without their `*.wants` links ([`dotfiles.md`](dotfiles.md)).
- Telling package-provided cron files apart from ones the user added (needs the package manager, like ETC-06).
- Keeping a new system's file when it differs from the backed-up one (RST-05).
- The programs units and cron jobs run, such as scripts in `/usr/local/bin`.
- `/etc/cron.hourly`, `cron.daily`, `cron.weekly` and `cron.monthly` scripts.
- Translating service names between distros, such as `cronie` and `cron` (TR-11), and non-systemd targets (TR-13).

## How it works

1. `backupAutomation` calls `DetectAutomation`, then `ValidateAutomationData`. If validation fails, the archive's `automation` is `null`.
2. `detectSystemDUnits` lists the top of `/etc/systemd/system` once. `enabledUnits` collects the names inside every `*.wants`, `*.requires` and `*.upholds` folder, plus the unit each alias points to. Each `.service`, `.timer` or `.target` entry that `isCustomSystemDUnit` accepts is read (`readFileContent`, regular files only); units with `X-Snappy=yes` are dropped. The rest are recorded with their mode and `is_enabled`.
3. `detectCronjobs` runs `crontab -l` (`readUserCrontab`). A missing `crontab` command, or a message saying there is no crontab, means no user crontab; any other failure is a warning. It then reads `/etc/crontab` and the regular files in `/etc/cron.d`, with their modes.
4. `createUnifiedTarball` stores the data in `unified_backup.json` and `BackupAutomation` adds each file under `automation/` (layout below).
5. On restore, `GenerateInstallScript` calls `WriteRestoreFiles`, which writes the files from the JSON into `automation/` beside the script. Then it appends `GenerateRestorationCommands`:
   - set `automation_dir` from `$(dirname "$0")`;
   - `sudo install -D -m <mode>` each unit, then `daemon-reload`;
   - `enable --now` each enabled unit by its full name;
   - `crontab` the user crontab, skipped when `id -u` is 0;
   - `sudo install` each system cron file;
   - print a note that cron jobs need a running cron service.

## Design decisions

### D1. Read only the top of `/etc/systemd/system`

- **Decision:** list that folder once instead of walking it.
- **Why:** systemd loads unit files only from the top of each unit folder. Everything in subfolders is either a drop-in or a link `systemctl enable` made, so walking counted every enabled unit twice, the duplicate check failed, and all automation was dropped.
- **Alternatives considered:** keep walking and skip `*.wants` folders (misses `*.requires`, `*.upholds` and any future link folder); drop duplicates by name (keeps reading links as units).

### D2. Read enabled state from the links, not from `systemctl`

- **Decision:** a unit is enabled if a link with its name sits in a `*.wants`, `*.requires` or `*.upholds` folder, or an alias in the same folder points to it.
- **Why:** those links are exactly what `systemctl enable` writes. Reading them needs no running systemd, works in tests and containers, and costs nothing because the folder is listed anyway.
- **Alternatives considered:** `systemctl is-enabled` per unit (needs systemd running, and a seam for tests); enabling every unit on restore, as before (starts units the user had disabled, and runs services that a timer triggers right away).

### D3. Skip masked units and aliases

- **Decision:** links to `/dev/null` and links to another unit in the same folder are not backed up.
- **Why:** a mask is not a unit file, and restoring it as one wrote an empty file. An alias is created again by `systemctl enable` from the unit's `Alias=` line; copying it as a separate file made that `enable` fail with "File exists".
- **Alternatives considered:** restore masks with `systemctl mask`. That needs a new field in the archive and belongs with the rest of the enabled and masked state (ETC-03).

### D4. Skip units that NixOS and snapd generate

- **Decision:** links into `/nix/store/` or `/etc/static/` count as package-managed, and units containing `X-Snappy=yes` are skipped.
- **Why:** on NixOS, `/etc/systemd/system` links into the Nix store, so every system unit would look hand-written, and restoring them would put NixOS's `systemd-journald` and `dbus` units over the new system's. snapd writes regular unit files that require a mount for one snap revision; the script installs the snap first, snapd writes the unit for the new revision, and copying the old one over it would break the snap.

### D5. Restore from the JSON, into a folder beside the script

- **Decision:** `WriteRestoreFiles` writes the files from `unified_backup.json` into `automation/` next to the install script, replacing older copies and leaving anything else there alone. The script finds that folder through `$0`.
- **Why:** the JSON is hash-checked and holds the content in every archive version, while old archives put cron files at tar paths that could collide. Next to the script, the files work whatever folder the user runs it from. The folder isn't cleared first because `dist/` is relative to wherever restore runs, and might hold someone else's `automation/`.
- **Alternatives considered:** extract the tar's `automation/` entries (unchecked, old layouts collide); bake an absolute path into the script (breaks if `dist/` moves); embed the files as heredocs (a line matching the delimiter breaks the script).

### D6. Destinations come from names, never from recorded paths

- **Decision:** units go to `/etc/systemd/system/<name>`, system cron files to `/etc/crontab` or `/etc/cron.d/<name>`. Names that aren't a single plain file name are skipped.
- **Why:** the script runs these copies as root. Taking the destination from the archive would let a damaged or crafted archive overwrite any file.

### D7. `install -D -m <mode>`, quoted values and `|| true` on every step

- **Decision:** copy with `install`, quote every name and path, and guard each line.
- **Why:** `install` replaces a symlink at the destination instead of writing through it into a package file, sets the mode and creates `/etc/cron.d` if it's missing. Quoting follows AGENTS.md §6.6, with `util.ShellQuote`. Each step is guarded so that one failure (no systemd in a container, a wrong sudo password) doesn't stop the rest; until #44 the script also ran under `set -e`, where one unguarded failure stopped everything after it.

### D8. Keep each file's mode, minus group and other write

- **Decision:** record each file's permission bits and restore them masked with `0644`. Archives without a mode get `0644`.
- **Why:** a unit holding a secret in `Environment=` is often `0600` and must not come back world-readable. Group or other write on a file root runs would let other users change it; cron also refuses such files.

### D9. `crontab -l` for the user's crontab

- **Decision:** run `crontab -l` instead of reading the spool file.
- **Why:** the spool path differs per distro (`/var/spool/cron/<user>` on Arch and Fedora, `/var/spool/cron/crontabs/<user>` on Debian) and is readable only by root. `crontab -l` works for the user everywhere.

### D10. Leave the user crontab alone when the script runs as root

- **Decision:** the script installs the user crontab only when `id -u` isn't 0.
- **Why:** `sudo ./restored_packages_install.sh` would otherwise install the user's jobs as root's crontab, where they run as root. `id -u` rather than bash's `$EUID`, which is empty when someone runs the script with `sh` on Debian or Ubuntu.

## Trade-offs

| We chose | We gave up | Why that's acceptable for now |
|---|---|---|
| Name-based enabled state | Enabled template instances (`foo@bar.service`) | Rare for hand-written units; ETC-03 reads state from systemd |
| Overwrite existing units, `/etc/crontab` and `/etc/cron.d` files on restore | Keeping the new system's version when it differs | Same as the rest of restore (AGENTS.md §5, RST-05); identical within a family |
| Files from the JSON | The tar's `automation/` entries go unused by restore | They stay for manual inspection; archive v2 (Phase 1) keeps one copy |

## Intentional limitations (not bugs)

- Units are restored, not the programs they start. A unit whose `ExecStart` points at a missing binary fails to start; the script carries on.
- Templates (`foo@.service`) are restored but never enabled, since only instances are enabled.
- A unit enabled with `systemctl add-wants` and no `[Install]` section is marked enabled, but `systemctl enable` can't link it again on the new system; systemd prints a warning and the script carries on.
- Restore enables only units that were enabled. Archives made before #39 never recorded that, so their units are copied but not enabled. Any archive of theirs that had an enabled custom unit has no automation at all (see Data format).
- Cron jobs need a running cron service. The script prints a note instead of installing or enabling one, because the service name differs per distro (TR-11).
- An alias made by hand with `ln -s`, without an `Alias=` line, isn't recreated.
- Files from an earlier restore stay in `dist/automation/` if the next backup doesn't name them; the script only reads the files it names.

## Left for later

| Item | Why not now | VISION ID / where it would go |
|---|---|---|
| Drop-in overrides | Needs package units too, and merge rules | ETC-02 |
| Enabled and masked state of all units, from systemd | Needs a running systemd and a format change | ETC-03 |
| systemd user units | Separate location and `systemctl --user` | ETC-04 |
| Only user-added system cron entries | Needs package-manager ownership checks | ETC-06 |
| Ask before replacing a differing file in `/etc` | Part of per-file conflict handling | RST-05 |
| Per-distro service names | Needs the translation engine | TR-11 |

## Known issues

- `/etc/crontab` and every non-empty `/etc/cron.d` file are captured, including package-provided ones such as cronie's `0hourly`, and restore overwrites the new system's copies. Across families this can install jobs that call scripts the new system doesn't have.

## Edge cases handled

- `/etc/systemd/system` missing: warning, no units. Unreadable: no units and a warning; cron is still read.
- An unreadable `*.wants` folder: warning; units in it count as not enabled.
- NixOS, where `/etc/systemd/system` and its units link into the Nix store: nothing captured.
- Units snapd wrote: skipped.
- Named pipes and other non-regular files among units or cron files: skipped, so the backup can't hang.
- No `crontab` command, or no crontab yet (the cronie, Debian cron and BusyBox messages): no user crontab, no warning. Other `crontab -l` failures: warning with crontab's message.
- A crontab or cron file with only comments and blank lines: skipped.
- Names that could leave their folder (`..`, `a/b`, empty) and unknown cron types: never written or restored.
- The script run from another folder, through a relative path, or with `sh`: works.
- The script run with `sudo`: the user crontab is skipped, with a message.
- No systemd on the new machine, or a failed `sudo`: each line fails on its own and the script continues.
- Unknown distro family: packages are skipped, automation is still restored.

## Data format and compatibility

Archive entries (new tar layout):

| Entry | From |
|---|---|
| `automation/systemd/<unit>` | A unit |
| `automation/cron/crontab` | `/etc/crontab` |
| `automation/cron/cron.d/<file>` | A file in `/etc/cron.d` |
| `automation/cron/user-crontab` | `crontab -l` |

- `systemd_services[].is_enabled` and `systemd_timers[].is_enabled` are now set. `is_active` is always `false`.
- New `mode` field on units and cron files (omitted when 0). Tar entries carry the restored mode.
- The user crontab's `path` is empty.
- `dist/automation/` beside the install script has the same layout. Its files are mode 0600; the script installs them with their recorded mode (the user crontab is read by `crontab`).
- Older archives restore: their files come from the JSON, so the old tar layout (`automation/cron/<file>`, `automation/cron/<user>`) doesn't matter. Their units were never marked enabled, so none are enabled, and their files get mode 0644. Archives made on a system with an enabled custom unit have `automation: null` and nothing to restore.

## Security and privacy

- Unit files, crontabs and cron files are stored unencrypted, in the JSON and the tar, and written to `dist/automation/` with mode 0600. A crontab line holding a secret is as exposed as the dotfiles (AGENTS.md §4.5).
- The binary never runs `sudo`. The script does, with destinations built from plain file names, every value quoted, and modes that never allow group or other write.

## Testing

- `internal/core/automation/automation_test.go`:
  - the unit scan: top level only, enabled links of every kind, aliases, masked units, NixOS and snap units, unreadable folders, pipes (with a timeout, so a regression fails instead of hanging) and modes;
  - `crontab -l` through a fake command on PATH;
  - archive entries, the exact script lines, `restoreMode`, unsafe names and `WriteRestoreFiles`.
- `internal/core/generator/scripts_test.go` and `scripts_integration_test.go`:
  - the files beside the script, and the unknown family;
  - running the script under bash with fake `sudo`, `install`, `systemctl`, `crontab` and `id`, from another folder, including every privileged step failing and a run as root.
- `internal/core/backup/backup_integration_test.go`: backup then restore, checking the script reads exactly the files restore unpacked.
- By hand: run a backup on a VM with an enabled custom service and timer, restore on a fresh VM, run the script, then check `systemctl is-enabled` and `crontab -l`.

## Changelog

| Date | PR | Change |
|---|---|---|
| 2027-01-02 | #47 | User unit files now come back with `~/.config`, but still aren't enabled (see [`dotfiles.md`](dotfiles.md)) |
| 2026-12-27 | #44 | `shellQuote` moved to `util.ShellQuote`, shared with the package sections; the script no longer uses `set -e` (see [`install-script.md`](install-script.md)) |
| 2026-12-26 | #39 | Context file written. Top-level unit scan with enabled state; masked units, aliases, NixOS and snap units skipped; restore unpacks files beside the script and enables only enabled units by full name; `crontab -l`; guarded, quoted script lines with recorded modes; unknown family still restores automation |
