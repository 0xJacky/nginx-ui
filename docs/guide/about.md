<script setup>
import { VPTeamMembers } from 'vitepress/theme';

const blogIcon = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" xml:space="preserve"><title>Blog</title><path d="M5 23c-2.2 0-4-1.8-4-4v-8h2v4.5c.6-.3 1.3-.5 2-.5 2.2 0 4 1.8 4 4s-1.8 4-4 4zm0-6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm19 2h-2C22 9.6 14.4 2 5 2V0c10.5 0 19 8.5 19 19zm-5 0h-2c0-6.6-5.4-12-12-12V5c7.7 0 14 6.3 14 14zm-5 0h-2c0-3.9-3.1-7-7-7v-2c5 0 9 4 9 9z"/></svg>';

const members = [
  {
    avatar: 'https://www.github.com/0xJacky.png',
    name: '0xJacky',
    title: 'Creator',
    links: [
      { icon: 'github', link: 'https://github.com/0xJacky' },
      { icon: { svg: blogIcon }, link: 'https://jackyu.cn' }
    ]
  },
{
    avatar: 'https://www.github.com/Hintay.png',
    name: 'Hintay',
    title: 'Developer',
    links: [
      { icon: 'github', link: 'https://github.com/Hintay' },
      { icon: { svg: blogIcon }, link: 'https://blog.kugeek.com' }
    ]
  },
{
    avatar: 'https://www.github.com/akinoccc.png',
    name: 'Akino',
    title: 'Developer',
    links: [
      { icon: 'github', link: 'https://github.com/akinoccc' },
      { icon: { svg: blogIcon }, link: 'https://akino.icu' }
    ]
  },
  {
    avatar: 'https://avatars.githubusercontent.com/u/126759922?s=200&v=4',
    name: 'Cursor',
    title: 'Developer',
    links: [
      { icon: 'github', link: "https://github.com/cursor/cursor" },
      { icon: { svg: blogIcon }, link: 'https://www.cursor.com/blog' }
    ]
  }
]
</script>

# What is Nginx UI?

![Dashboard](/assets/dashboard_en.png)

<div class="tip custom-block" style="padding-top: 8px">

Just want to try it out? Skip to the [Quickstart](./getting-started).

</div>

Nginx UI is a comprehensive web-based interface designed to simplify the management and configuration of Nginx single-node and cluster nodes.
It offers real-time server statistics, Nginx performance monitoring, AI-powered ChatGPT assistance,
the code editor that supports LLM Code Completion,
one-click deployment, automatic renewal of Let's Encrypt certificates, and user-friendly editing tools for website configurations. Additionally, Nginx UI provides
features such as online access to Nginx logs, automatic testing and reloading of configuration files, a web terminal,
dark mode, and responsive web design. Built with Go and Vue, Nginx UI ensures a seamless and efficient experience for
managing your Nginx server.

## Find Your Way

Find the task you have in mind and go to its guide:

| I want to | Guide |
| --- | --- |
| Install Nginx UI and finish the setup | [Getting Started](./getting-started) |
| Put a first site online with HTTPS | [Create your first site](./first-site) |
| Manage sites, TCP/UDP streams and configuration files | [Sites](./sites), [Streams](./streams), [Configuration files](./configs) |
| Balance requests across several servers | [Upstream groups](./upstreams) |
| Issue, import and renew certificates | [Certificates](./certificates) |
| Manage DNS records and dynamic DNS | [DNS and DDNS](./dns) |
| Restrict who can reach a site | [Protect sites](./protect-sites) |
| Watch servers, sites and traffic | [Dashboard](./dashboard), [Nginx logs](./logs), [Traffic intelligence](./traffic-inspection) |
| Get a message when something fails | [Notifications](./notifications) |
| Add users, single sign-on and MFA | [Users and sign-in](./users) |
| Run several servers | [Nodes and namespaces](./nodes-and-namespaces) |
| Back up, move or upgrade an installation | [Back up and restore](./backup-restore), [Upgrade Nginx UI](./upgrade) |
| Add functions with plugins | [Use plugins](./plugins) |
| Automate changes from scripts or AI agents | [Command line](./cli), [Ingress API](./ingress), [MCP](./mcp) |
| Fix a problem | [Troubleshooting](./troubleshooting) |

## Features

- Edit sites in a block editor or in a code editor with syntax highlighting and LLM code completion.
- Test the configuration and reload Nginx after a change. Earlier versions are kept, so you can compare and restore them.
- Issue Let's Encrypt certificates and renew them automatically.
- Watch CPU, memory, load, disk and network, with a history, and the status of your sites and upstream servers.
- Search indexed Nginx logs, and see traffic on a dashboard and visitor maps.
- Give each user an administrator or read-only role, and protect accounts with MFA, passkeys and single sign-on.
- Mirror operations to several nodes.
- Export encrypted backups of the Nginx and Nginx UI configuration.
- Ask an AI assistant about a configuration, with the model provider you choose.
- Install signed plugins from the marketplace, an uploaded file or an offline directory.
- Use a web terminal, dark mode and a responsive layout.
- Run it as a single executable, built with Go and Vue.

## Available Platforms

Nginx UI is available on the following platforms:

- macOS 11 Big Sur and later (amd64 / arm64)
- Linux 2.6.23 and later (x86 / amd64 / arm64 / armv5 / armv6 / armv7)
    - Including but not limited to Debian 7 / 8, Ubuntu 12.04 / 14.04 and later, CentOS 6 / 7, Arch Linux
- FreeBSD
- OpenBSD
- Dragonfly BSD
- Openwrt

## Internationalization

We proudly offer official support for:

- English
- Simplified Chinese
- Traditional Chinese

As non-native English speakers, we strive for accuracy, but we know there's always room for improvement. If you spot any issues, we'd love your feedback!

Thanks to our amazing community, additional languages are also available! To contribute translations, see the [translation guide](./dev-translate).

## Our Team

<VPTeamMembers size="small" :members="members" />
