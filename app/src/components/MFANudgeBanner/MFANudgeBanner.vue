<script setup lang="ts">
import publicApi from '@/api/public'
import { readMFANudgeDismissed, shouldShowMFANudge, writeMFANudgeDismissed } from '@/lib/auth/mfaNudge'
import { useUserStore } from '@/pinia'

const router = useRouter()
const userStore = useUserStore()
const { info, isReadOnly, twoFAStatus } = storeToRefs(userStore)

// The 2FA status and the demo flag both describe the node this browser
// signed in to, not the selected node. The banner stays hidden until the
// probe answers, so the demo, where enrolment is refused, never flashes it.
const isDemoResolved = ref(false)
const isDemo = ref(false)
publicApi.getLocalNodeInfo()
  .then(nodeInfo => {
    isDemo.value = nodeInfo.demo === true
  })
  .catch(() => {})
  .finally(() => {
    isDemoResolved.value = true
  })

function browserStorage(): Storage | undefined {
  try {
    return window.localStorage
  }
  catch {
    return undefined
  }
}

const userId = computed(() => info.value?.id)
const dismissed = ref(false)

// Dismissal belongs to one user in one browser, so another account signing
// in here still sees its own reminder.
watch(userId, id => {
  dismissed.value = readMFANudgeDismissed(browserStorage(), id)
}, { immediate: true })

const isVisible = computed(() => shouldShowMFANudge({
  status: twoFAStatus.value,
  userId: userId.value,
  isDemo: !isDemoResolved.value || isDemo.value,
  dismissed: dismissed.value,
}))

function dismiss() {
  writeMFANudgeDismissed(browserStorage(), userId.value)
  dismissed.value = true
}

function openEnrolment() {
  router.push('/profile')
}

function openPolicy() {
  router.push({
    path: '/preference',
    query: { tab: 'auth' },
  })
}
</script>

<template>
  <AAlert
    v-if="isVisible"
    class="mfa-nudge"
    type="warning"
    show-icon
    closable
    :title="$gettext('Your account has no second factor')"
    @close="dismiss"
  >
    <template #description>
      <div v-if="isReadOnly">
        {{ $gettext('Set up an authenticator app or a passkey to protect your sign-in.') }}
      </div>
      <div v-else>
        {{ $gettext('Sensitive actions are only confirmed with step-up verification for accounts that have an authenticator app or a passkey. Set one up, then consider turning on \'Require MFA for all users\' so every account must enroll.') }}
      </div>
      <AFlex class="mt-2" wrap="wrap" gap="small">
        <AButton size="small" type="primary" @click="openEnrolment">
          {{ $gettext('Set up 2FA') }}
        </AButton>
        <AButton v-if="!isReadOnly" size="small" @click="openPolicy">
          {{ $gettext('Require MFA for all users') }}
        </AButton>
      </AFlex>
    </template>
  </AAlert>
</template>

<style lang="less" scoped>
// Lines up with the page content below, which the layout pads by 20px.
.mfa-nudge {
  margin: 20px 20px 0;

  // The page content has no side padding on phones either.
  @media (max-width: 512px) {
    margin: 12px 0 0;
  }
}
</style>
