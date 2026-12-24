# Calendar and Drive · X_WORK β

`x_work cal` and `x_work drive` share the interactive prompt, history, completion and Todoist rail. The Windows frontend runs a local Node.js 24 companion. Requests and responses travel over pipes. The companion uses the installed provider modules for authentication and typed API calls. Each command resolves its provider and account before dispatch.

Use `x_cal --demo` or `x_drive --demo` to explore the built-in sample data. Commands in an interactive session share the current calendar, directory, results and item numbers. Start a fresh prompt with a workspace or account flag for a predictable starting point.

## Google Calendar

```powershell
x_cal --account main auth
x_cal --account main agenda
x_cal --tz Asia/Shanghai week
x_cal search planning --from 2026-12-01 --until 2027-01-01
x_cal conflicts
x_cal freebusy
x_cal --offline agenda
x_cal add tomorrow 14:00 +45m Review --dry-run
```

Inside the prompt, use `calendars` then `use N`. `account main` and `account second` switch Google accounts. `today`, `day YYYY-MM-DD`, `week`, `month YYYY-MM`, `prev` and `next` navigate dates. The end of `agenda FROM UNTIL` is exclusive. `open N` reads an event. `todo N [title]` sends a task title and available event link to Todoist.

`add`, `move N tomorrow 13:00 14:00`, `rename N TITLE` and `edit N @patch.json` can change a real calendar immediately. Preview with `--dry-run`. Deletions, responses, guest changes and notifications require `--apply`. Use `--notify --apply` when inviting attendees. A successful event update does not automatically send a separate notification.

Drive access does not imply Calendar access. `x_cal --account second auth` reports the active authorization source. If the calendar grant is missing, `x_cal --account second login --apply` opens the Google account selector. Complete consent in the browser. The callback checks state, PKCE and the selected account, and saves an account-specific protected grant for this client.

The [gcalcli](https://github.com/insanum/gcalcli) agenda, search and conflict workflows and [khal](https://github.com/pimutils/khal) calendar navigation informed the design. Use the [Google Calendar API reference](https://developers.google.com/workspace/calendar/api/v3/reference) for event payloads.

## Drive

| Slot | Source | Direct prompt |
| --- | --- | --- |
| 1 | Google Drive, main | `x_drive -w 1` |
| 2 | Google Drive, second | `x_drive -w 2` |
| 3 | Personal OneDrive | `x_drive -w 3` |
| 4 | Quark Drive | `x_drive -w 4` |

Use `workspace` for the configured shortcut directory and `pwd` to confirm location. `ls`, `cd N`, `cd ..`, `cd /`, `open N`, `info N`, `search WORD`, `next`, `prev` and `all` browse files. Use `todo N [title]` to tag the selected entry. Use `sync` to refresh the current view.

```powershell
x_drive -w 1 workspace
x_drive --offline -w 1 workspace
x_drive -w 2 ls
x_drive -w 3 mkdir Reports --dry-run
x_drive -w 4 workspace
```

- `upload PATH [NAME]`, `download N PATH` and `export N PATH` transfer files. `transfers` and `resume ID` expose supported resumable transfers. A resumed upload checks the account, file identity and server offset.
- `mkdir NAME`, `rename N NAME`, `cp N FOLDER [NAME]` and `mv N FOLDER` can change real files. Use `--dry-run` before a change. Provider support varies.
- Google offers `touch NAME`, `star N`, `unstar N`, `permissions N`, `trash N --apply` and `restore N`. `rm N --permanent --apply` is permanent. `share N EMAIL --apply` grants read access.
- OneDrive offers `rm N --apply` and `share N --apply`. The latter creates an anonymous viewing link.
- Quark supports its native transfer operations including `saveas URL --apply`. Its provider does not expose a general remote delete operation.

See [glotlabs/gdrive](https://github.com/glotlabs/gdrive) for command-oriented Drive workflows, [Google Drive files](https://developers.google.com/workspace/drive/api/reference/rest/v3/files) and [Microsoft Graph driveItem](https://learn.microsoft.com/en-us/graph/api/resources/driveitem) for provider payloads.

## Provider commands and local setup

`tools` lists the current registry. Use `tools FILTER` where supported, `schema NAME` for the input shape and `call NAME @input.json` for a provider call. Inspect the account and JSON before adding `--apply` to a write. The local beta catalog includes nine calendar commands and 103 Drive commands and aliases, including Docs, Sheets, Slides, OneDrive and Quark. These are registry counts. Availability depends on each account's permissions and the installed provider version.

The Windows installation places `x_cal.exe`, `x_drive.exe` and `x_todo.exe` together. The `cloud` subdirectory contains the runtime `.mjs` files. A private `cloud/accounts.json` may point `base` to the installed Microsoft and Quark provider directory and `google` to the Google provider directory. These are directory paths, never tokens. The source checkout can locate the sibling projects `personal_agent` and `WSMonitorTopology` by default. Existing accounts are reused. No project rule files are loaded into the CLI.

Windows DPAPI protects cached query results and local OAuth state. `--offline` reads matching cached results and rejects remote writes. It does not enqueue deferred operations. Local downloads and exports are ordinary user files. Keep runtime bindings, OAuth grants, transfer sessions and personal documents outside version control.

```powershell
node --test .\cloud\*.test.mjs
```
