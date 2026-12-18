# x-ui

[简体中文](README.md) | [繁體中文](README.zh-TW.md) | English | [العربية](README.ar.md)

A proxy management panel for multiple nodes, protocols and users.

> **The new version is being rewritten and cannot be installed yet.** The `main` branch contains the new code. Features and data structures may change at any time.

## What's in the new version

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

Data from 0.3.x is not compatible with the new version, so a direct upgrade is not possible.

## Screenshots

| Nodes | Users |
|---|---|
| ![Nodes](media/en-US/nodes.png) | ![Users](media/en-US/users.png) |
| **Plans** | **Certificates** |
| ![Plans](media/en-US/plans.png) | ![Certificates](media/en-US/certificates.png) |

## Install the old version

The version currently available for installation is 0.3.2:

```bash
bash <(curl -Ls https://raw.githubusercontent.com/vaxilu/x-ui/0.3.2/install.sh) 0.3.2
```

For the old code and documentation (in Simplified Chinese), see [0.3.2](https://github.com/vaxilu/x-ui/tree/0.3.2).

## Star history

[![Star history](https://api.star-history.com/svg?repos=vaxilu/x-ui&type=Date)](https://star-history.com/#vaxilu/x-ui&Date)

## License

[GPL-3.0](LICENSE)
