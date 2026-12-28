<script setup lang="ts">
import { InfoCircleOutlined } from '@antdv-next/icons'
import { SettingPanel, SettingRow } from '@/components/SettingPanel'
import useSystemSettingsStore from '../store'

const systemSettingsStore = useSystemSettingsStore()
const { data } = storeToRefs(systemSettingsStore)

const modeOptions = computed(() => [
  {
    label: $gettext('Observe'),
    value: 'observe',
  },
  {
    label: $gettext('Enforce (experimental)'),
    value: 'enforce',
  },
])
</script>

<template>
  <div v-if="data?.inspect">
    <SettingPanel
      :title="$gettext('Traffic Inspection')"
      :description="$gettext('Nginx sends each request of the inspected sites, and each session of the inspected streams, to Nginx UI over syslog. Nothing is written to log files and nothing is indexed. Requests are checked for attacks and kept in a database of their own that is pruned and vacuumed automatically.')"
    >
      <SettingRow
        :title="$gettext('Enable Traffic Inspection')"
        :description="$gettext('Starts the receiver. Choose the sites to inspect under Intelligence, Coverage.')"
        path="inspect.enabled"
      >
        <ASwitch v-model:checked="data.inspect.enabled" />
      </SettingRow>
      <SettingRow
        :title="$gettext('Listen Address')"
        :description="$gettext('The UDP address nginx sends to. It must be reachable from nginx only.')"
        path="inspect.listen_address"
        config-file="inspect"
        :value="data.inspect.listen_address"
      />
      <SettingRow
        :title="$gettext('Database')"
        path="inspect.database_path"
        config-file="inspect"
        :value="data.inspect.database_path || $gettext('inspect.db next to app.ini')"
      />
      <SettingRow
        :title="$gettext('Country Lookup')"
        :description="$gettext('Adds the country of the client to every request, from the country database built into Nginx UI.')"
        path="inspect.country_lookup"
      >
        <ASwitch v-model:checked="data.inspect.country_lookup" />
      </SettingRow>
    </SettingPanel>

    <SettingPanel
      :title="$gettext('Capture')"
      :description="$gettext('What nginx sends besides the request line, the status, the timing and the TLS and upstream details. Known credentials are replaced before anything is stored.')"
    >
      <SettingRow
        :title="$gettext('Extra Request Headers')"
        :description="$gettext('Headers to record in addition to the common ones, such as X-Api-Version.')"
        path="inspect.capture_headers"
      >
        <ASelect
          v-model:value="data.inspect.capture_headers"
          mode="tags"
          :open="false"
          class="w-full md:w-100"
          :token-separators="[',', ' ']"
          :placeholder="$gettext('Header names')"
        />
      </SettingRow>
      <SettingRow
        :title="$gettext('Request Body')"
        :description="$gettext('Off by default. Stores the body of uploads and form posts, never of responses.')"
        path="inspect.capture_request_body"
      >
        <ASwitch v-model:checked="data.inspect.capture_request_body" />
      </SettingRow>
      <SettingRow
        :title="$gettext('Maximum Body Size')"
        path="inspect.max_body_bytes"
      >
        <template #tags>
          <ATooltip :title="$gettext('Needs $request_body in the inspection log format: turn on Request Body above. A longer body is cut to this size, not skipped. Bodies over client_body_buffer_size arrive empty.')">
            <InfoCircleOutlined class="cursor-help text-gray-400" />
          </ATooltip>
        </template>
        <ASpaceCompact>
          <AInputNumber v-model:value="data.inspect.max_body_bytes" :min="0" class="w-30" />
          <ASpaceAddon>{{ $gettext('Bytes') }}</ASpaceAddon>
        </ASpaceCompact>
      </SettingRow>
    </SettingPanel>

    <SettingPanel
      :title="$gettext('Storage')"
      :description="$gettext('The summaries count every request. Single requests are stored up to the rate below; requests with a finding or a server error are stored up to ten times that.')"
    >
      <SettingRow
        :title="$gettext('Keep Requests')"
        path="inspect.retention_hours"
      >
        <ASpaceCompact>
          <AInputNumber v-model:value="data.inspect.retention_hours" :min="1" class="w-30" />
          <ASpaceAddon>{{ $gettext('Hours') }}</ASpaceAddon>
        </ASpaceCompact>
      </SettingRow>
      <SettingRow
        :title="$gettext('Keep Findings and Summaries')"
        path="inspect.finding_retention_days"
      >
        <ASpaceCompact>
          <AInputNumber v-model:value="data.inspect.finding_retention_days" :min="1" class="w-30" />
          <ASpaceAddon>{{ $gettext('Days') }}</ASpaceAddon>
        </ASpaceCompact>
      </SettingRow>
      <SettingRow
        :title="$gettext('Maximum Database Size')"
        :description="$gettext('When the file grows past it, the oldest requests are removed first.')"
        path="inspect.max_database_mb"
      >
        <ASpaceCompact>
          <AInputNumber v-model:value="data.inspect.max_database_mb" :min="16" class="w-30" />
          <ASpaceAddon>MB</ASpaceAddon>
        </ASpaceCompact>
      </SettingRow>
      <SettingRow
        :title="$gettext('Stored Requests per Second')"
        path="inspect.max_events_per_second"
      >
        <AInputNumber v-model:value="data.inspect.max_events_per_second" :min="1" class="w-30" />
      </SettingRow>
    </SettingPanel>

    <SettingPanel
      :title="$gettext('Blocking')"
      :description="$gettext('Observe only records and scores. Enforce also blocks a client whose risk score reaches the threshold. Blocks reach nginx through the blocklist source of traffic inspection blocks; local, private and whitelisted addresses are never blocked automatically.')"
    >
      <SettingRow
        :title="$gettext('Mode')"
        path="inspect.mode"
      >
        <ASegmented v-model:value="data.inspect.mode" :options="modeOptions" class="max-w-full overflow-x-auto" />
      </SettingRow>
      <AAlert
        v-if="data.inspect.mode === 'enforce'"
        class="my-4"
        show-icon
        type="warning"
        :title="$gettext('Ordinary visitors can be blocked by mistake')"
      >
        <template #description>
          <p class="mb-2">
            {{ $gettext('Automatic blocking is experimental. Another website can make the browser of a visitor send requests that look like attacks, and everybody behind a shared address is blocked together.') }}
          </p>
          <p class="mb-0">
            {{ $gettext('To unblock somebody, remove the block under Intelligence, Blocks, and add an exception there so that it does not happen again. Going back to Observe stops new blocks; the present ones last until they end or are removed.') }}
            <RouterLink to="/intelligence/blocks">
              {{ $gettext('Open blocks') }}
            </RouterLink>
          </p>
        </template>
      </AAlert>
      <SettingRow
        :title="$gettext('Block at Risk Score')"
        :description="$gettext('A critical finding adds 20, a high one 10, a medium one 5. Scores halve every hour.')"
        path="inspect.auto_block_score"
      >
        <AInputNumber v-model:value="data.inspect.auto_block_score" :min="1" class="w-30" />
      </SettingRow>
      <SettingRow
        :title="$gettext('Block For')"
        path="inspect.auto_block_minutes"
      >
        <ASpaceCompact>
          <AInputNumber v-model:value="data.inspect.auto_block_minutes" :min="1" class="w-30" />
          <ASpaceAddon>{{ $gettext('Minutes') }}</ASpaceAddon>
        </ASpaceCompact>
      </SettingRow>
    </SettingPanel>
  </div>
</template>
