# x-ui

[简体中文](README.md) | [繁體中文](README.zh-TW.md) | English | [العربية](README.ar.md)

A proxy management panel for multiple nodes, protocols and users.

## Features

- Manage multiple nodes from one panel, with online status and system load
- Users, plans and node groups, with traffic, speed and device limits per plan
- Automatic monthly traffic reset, configurable per plan
- User subscriptions in share link, Clash, Stash and sing-box formats
- VLESS, VMess, Trojan and Shadowsocks, with REALITY support
- Automatic certificate issuance and renewal, or upload your own certificates
- Built-in web interface, with HTTPS enabled by choosing a certificate in settings
- Commands to reset an admin password and turn off HTTPS
- SQLite and MySQL databases
- Mobile-friendly web interface with multiple languages and dark mode

## Installation

Requires Linux with systemd (amd64 or arm64). Run as root:

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh)
```

1. Set the admin username and password when prompted, or press Enter to use `admin` and a random password. The panel address and account are shown when installation finishes. The default port is 54321.
2. On the Nodes page, click **Add node**. After saving, copy the install command and run it as root on the node server. The node server must be able to reach the panel address. The panel and a node can share the same server.

Data from 0.3.x is not compatible with the new version, so a direct upgrade is not possible. To switch to the new version on the same server, back up and uninstall the old version first. Uninstalling deletes all of its data.

## Updating

Run the install command again to update the panel. Node servers then update to the same version automatically without interrupting proxy connections. To install a specific version, add it to the end of the command, such as `1.0.0`.

To update the Xray core, click **Update cores** on the Nodes page. Proxy connections are briefly interrupted during the update.

## Maintenance commands

```bash
x-ui reset-password        # Reset the admin password
x-ui disable-https         # Turn off HTTPS for the panel
journalctl -u x-ui -f      # View panel logs
```

The configuration file is `/etc/x-ui/x-ui.conf`. Edit it to change the listening port or use MySQL, then run `systemctl restart x-ui`. Switching to MySQL does not migrate existing data. Run `x-ui reset-password` to get a new password.

## Uninstalling

```bash
# Uninstall the panel, keeping the configuration and data in /etc/x-ui
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-panel.sh) uninstall

# Uninstall a node (run on the node server)
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/main/install-server.sh) uninstall
```

## Screenshots

| Nodes | Users |
|---|---|
| ![Nodes](media/en-US/nodes.png) | ![Users](media/en-US/users.png) |
| **Plans** | **Certificates** |
| ![Plans](media/en-US/plans.png) | ![Certificates](media/en-US/certificates.png) |

## Install the old version

Version 0.3.2 is no longer updated but can still be installed:

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/0.3.2/install.sh) 0.3.2
```

For the old code and documentation (in Simplified Chinese), see [0.3.2](https://github.com/vaxilu/x-ui/tree/0.3.2).

## Star history

[![Star history](https://api.star-history.com/svg?repos=vaxilu/x-ui&type=Date)](https://star-history.com/#vaxilu/x-ui&Date)

## License

[GPL-3.0](LICENSE)
