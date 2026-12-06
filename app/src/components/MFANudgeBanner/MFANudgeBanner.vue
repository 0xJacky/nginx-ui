<script setup lang="ts">
import { readMFANudgeDismissed, shouldShowMFANudge, writeMFANudgeDismissed } from '@/lib/auth/mfaNudge'
import { onNodeScopeReset } from '@/lib/node/nodeScope'
import { useGlobalStore, useUserStore } from '@/pinia'

const router = useRouter()
const userStore = useUserStore()
const globalStore = useGlobalStore()
const { info, twoFAStatus } = storeToRefs(userStore)
const { isDemo } = storeToRefs(globalStore)

// Stays hidden until the demo probe answers, so the demo, where enrolment is
// refused, never flashes it. A node switch resets the flag, so probe again.
const isDemoResolved = ref(false)

function probeDemo() {
  isDemoResolved.value = false
  void globalStore.ensureDemoFlag().then(() => {
    isDemoResolved.value = true
  })
}

probeDemo()
onUnmounted(onNodeScopeReset(() => {
  // Let the store drop its probe first.
  void nextTick(probeDemo)
}))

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
      <div>
        {{ $gettext('Sensitive actions are only confirmed with step-up verification for accounts that have an authenticator app or a passkey. Set one up, then consider turning on \'Require MFA for all users\' so every account must enroll.') }}
      </div>
      <AFlex class="mt-2" wrap="wrap" gap="small">
        <AButton size="small" type="primary" @click="openEnrolment">
          {{ $gettext('Set up 2FA') }}
        </AButton>
        <AButton size="small" @click="openPolicy">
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
