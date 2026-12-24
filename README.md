# X_WORK

Combo for terminal clients share one PowerShell launcher. Open the picker with `x_work` or jump straight to a client by name or number.

| Key | Repository | Command | What you can do |
| :--: | --- | --- | --- |
| **1** | [x_mail](https://github.com/Bowen-Xue-ac2/x_mail) | `x_work mail` | Read the inbox or open a read-only mail prompt with `x_work mail shell`. |
| **2** | [x_slack](https://github.com/Bowen-Xue-ac2/x_slack) | `x_work slack` | Switch workspaces, follow threads and send direct messages. |
| **3** | [x_notion](https://github.com/Bowen-Xue-ac2/x_notion) | `x_work notion` | Browse Favorites, create a subpage with `mkdir` and edit Markdown in Vim. |
| **4** | [x_vpn](https://github.com/Bowen-Xue-ac2/x_vpn) | `x_work vpn` | Inspect Mihomo status, select nodes and view logs. |
| **5** | [x_git](https://github.com/Bowen-Xue-ac2/x_git) | `x_work git` | Explore contribution dates, open remote repositories and check GitHub Inbox. |

## Using the picker

Move with **↑ / ↓** or **K / J**, then press **Enter**. A number from **1** to **5** launches a client directly. **Q** or **Esc** closes the picker.

```powershell
x_work --list
x_work --no-color
x_work 2 -w 2
x_work notion --demo
x_work vpn status --json
x_work git
```

Arguments after the client name go to that client. Each client manages its own credentials and runtime settings. Opening the VPN console can start a stopped core on installations configured for automatic startup.

## Get the source

```powershell
git clone --recurse-submodules https://github.com/Bowen-Xue-ac2/x_work.git X_WORK
Set-Location X_WORK
.\x_work.ps1 --list
```

Already cloned the hub? Run `git submodule update --init --recursive` from the root to check out the recorded client versions. Each directory links to a separate repository with its own history and build instructions.

### Windows launcher

Build and configure the clients you need using the repositories above. The picker runs the corresponding PowerShell or command wrapper in `%LOCALAPPDATA%\Microsoft\WindowsApps`. The wrappers supply any required paths and startup flags. Cloning the source alone lets you list the clients. Launching one requires its wrapper and executable.

The mail, Slack, Notion and GitHub wrappers are `x_mail.ps1`, `x_slack.ps1`, `x_notion.ps1` and `x_git.ps1`. The VPN entry accepts `vpn`, `x_vpn` and `vpn_x`. It uses `x_vpn.cmd` when present and falls back to `vpn_x.cmd`, so an existing installation can keep its core and profile paths.

Run `.\x_work.ps1` from the checkout, or place the script in a directory on your PowerShell `PATH` to use `x_work` from anywhere. Keep accounts, tokens, local workspace settings and Mihomo subscriptions outside the source tree.

## Updating a client

Publish the signed client commit in its own repository first. Then update its recorded revision here. For example, after pushing a change to `x_slack`, run these commands at the hub root.

```powershell
git add -- x_slack
git diff --cached --submodule=log
git commit -S -s -m "Update x_slack"
git push origin main
```

With Git configured for GnuPG, `-S` signs the commit and `-s` adds the [Developer Certificate of Origin](https://developercertificate.org/) sign-off.
