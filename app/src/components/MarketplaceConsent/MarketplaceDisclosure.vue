<script setup lang="ts">
import gettext from '@/gettext'
import { catalogHosts, marketplaceDocsUrl } from '@/lib/plugin/marketplaceConsent'

const props = defineProps<{
  /** Catalog URLs the node reads, the official one included. */
  sources?: readonly string[]
}>()

const docsUrl = computed(() => marketplaceDocsUrl(gettext.current))

// The official catalog is named even when the node did not report its sources.
const hosts = computed(() => {
  const list = catalogHosts(props.sources)
  return list.length > 0
    ? list.join(', ')
    : 'plugins.nginxui.com'
})
</script>

<template>
  <div class="marketplace-disclosure">
    <p>
      {{ $gettext('The plugin marketplace is an online catalog. Using it means Nginx UI sends requests to the internet, also in the background. This is what they are.') }}
    </p>

    <h4>{{ $gettext('What is contacted') }}</h4>
    <ul>
      <li>
        {{ $gettext('The plugin catalogs: %{hosts}. The official catalog also serves the list of partner signing keys.', { hosts }) }}
      </li>
      <li>
        {{ $gettext('The addresses a catalog lists for plugin descriptions and packages. For the official catalog they are on GitHub. Nginx UI fetches GitHub files through the GitHub proxy set in Preferences, which is cloud.nginxui.com unless you changed it, and directly from GitHub when the proxy refuses.') }}
      </li>
      <li>
        {{ $gettext('While the marketplace is open, your browser loads plugin icons and screenshots directly from the catalog hosts, plugin-media.nginxui.com, the hosts of the plugin packages and GitHub. The description and the release notes of a plugin can also show images from any host its author chose. These loads come from your browser, so they show its IP address and, as the referrer, the address of this Nginx UI.') }}
      </li>
    </ul>

    <h4>{{ $gettext('When requests are sent') }}</h4>
    <ul>
      <li>
        {{ $gettext('About 5 minutes after Nginx UI starts and then once a day: to refresh the catalog, check the installed plugins for updates and, if automatic updates are on, install them.') }}
      </li>
      <li>
        {{ $gettext('When Nginx UI starts and once a day: to refresh the partner key list, to install the DNS-01 plugin when a certificate uses DNS-01 and the plugin is missing, and to update an official plugin that stopped working after an Nginx UI upgrade.') }}
      </li>
      <li>
        {{ $gettext('When you open the Plugins page or the marketplace, view a plugin, install or update one, test a catalog address, or sync plugins to cluster nodes.') }}
      </li>
      <li>
        {{ $gettext('With automatic cluster sync on for a plugin: whenever a node is behind, which is checked every 10 minutes.') }}
      </li>
    </ul>

    <h4>{{ $gettext('What the requests carry') }}</h4>
    <ul>
      <li>
        {{ $gettext('They are plain downloads of files (GET requests) over HTTPS. Plain HTTP is only used for a catalog or proxy address you set with http://, or for downloads after you allowed insecure download addresses.') }}
      </li>
      <li>
        {{ $gettext('Nginx UI adds no instance ID, no account and no list of your installed plugins.') }}
      </li>
      <li>
        {{ $gettext('Like any request, they show the server your public IP address, and a download shows which plugin and version was requested.') }}
      </li>
    </ul>

    <h4>{{ $gettext('Your choice') }}</h4>
    <ul>
      <li>
        {{ $gettext('If you allow them, the marketplace works as described above.') }}
      </li>
      <li>
        {{ $gettext('If you do not, Nginx UI sends none of these requests. Plugins still install from uploaded files and from the offline packages directory. Certificates that use DNS-01 need the DNS-01 plugin, which the official Docker image includes and other installations then have to install from a file.') }}
      </li>
      <li>
        {{ $gettext('You can change this at any time in Preferences > Plugins > Marketplace Requests.') }}
      </li>
    </ul>

    <a :href="docsUrl" target="_blank" rel="noopener noreferrer">
      {{ $gettext('Read more in the documentation') }}
    </a>
  </div>
</template>

<style lang="less" scoped>
.marketplace-disclosure {
  color: var(--ant-color-text);

  p {
    margin: 0 0 12px;
  }

  h4 {
    margin: 12px 0 4px;
    font-size: 14px;
    font-weight: 600;
    color: var(--ant-color-text-heading);
  }

  ul {
    margin: 0 0 8px;
    padding-inline-start: 20px;
    color: var(--ant-color-text-secondary);
  }

  li {
    margin-bottom: 2px;
  }
}
</style>
