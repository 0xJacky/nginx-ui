<script setup lang="ts">
import { SettingPanel, SettingRow } from '@/components/SettingPanel'
import { CA_SERVER_OPTIONS } from '@/constants/acme'
import useSystemSettingsStore from '../store'

const systemSettingsStore = useSystemSettingsStore()
const { data, errors } = storeToRefs(systemSettingsStore)
</script>

<template>
  <div>
    <SettingPanel :title="$gettext('Issuing')">
      <SettingRow
        :title="$gettext('Email')"
        :description="$gettext('Contact address registered with the certificate authority.')"
        path="cert.email"
        config-file="cert"
        :value="data.cert.email"
      />
      <SettingRow
        :title="$gettext('CADir')"
        :description="$gettext('Service that issues certificates. Leave empty to use the default.')"
        path="cert.ca_dir"
        :error="errors?.cert?.ca_dir === 'url' ? $gettext('The url is invalid') : undefined"
      >
        <AAutoComplete
          v-model:value="data.cert.ca_dir"
          :options="CA_SERVER_OPTIONS"
          :placeholder="$gettext('Select or enter a CA directory URL')"
          :status="errors?.cert?.ca_dir ? 'error' : undefined"
          allow-clear
          class="w-80"
        />
      </SettingRow>
      <SettingRow
        :title="$gettext('HTTP Challenge Port')"
        :description="$gettext('Port that answers validation requests while a certificate is being issued.')"
        path="cert.http_challenge_port"
        :error="errors?.cert?.http_challenge_port ? $gettext('Enter a port number between 1 and 65535') : undefined"
      >
        <AInputNumber
          v-model:value="data.cert.http_challenge_port"
          :min="1"
          :max="65535"
          :precision="0"
          :status="errors?.cert?.http_challenge_port ? 'error' : undefined"
          class="w-30"
        />
      </SettingRow>
    </SettingPanel>

    <SettingPanel :title="$gettext('Renewal')">
      <SettingRow
        :title="$gettext('Certificate Renewal Threshold')"
        :description="$gettext('Renew certificates when their remaining validity is less than or equal to this value.')"
        path="cert.renewal_interval"
      >
        <ASpaceCompact>
          <AInputNumber
            v-model:value="data.cert.renewal_interval"
            :min="1"
            :max="90"
            class="w-30"
          />
          <ASpaceAddon>{{ $gettext('Days') }}</ASpaceAddon>
        </ASpaceCompact>
      </SettingRow>
      <SettingRow
        :title="$gettext('Renew After Issuance')"
        :description="$gettext('Also renew certificates this many days after they were issued, even if the threshold is not reached yet. 0 turns this off. With less than 7 days, renewals can run into the rate limits of the certificate authority.')"
        path="cert.renew_after_issuance_days"
        :error="errors?.cert?.renew_after_issuance_days ? $gettext('Enter a number of days between 0 and 365') : undefined"
      >
        <ASpaceCompact>
          <AInputNumber
            v-model:value="data.cert.renew_after_issuance_days"
            :min="0"
            :max="365"
            :precision="0"
            :status="errors?.cert?.renew_after_issuance_days ? 'error' : undefined"
            class="w-30"
          />
          <ASpaceAddon>{{ $gettext('Days') }}</ASpaceAddon>
        </ASpaceCompact>
      </SettingRow>
    </SettingPanel>
  </div>
</template>
