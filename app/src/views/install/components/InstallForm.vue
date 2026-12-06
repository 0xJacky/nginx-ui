<script setup lang="ts">
import type { FormInstance } from 'antdv-next'
import { LockOutlined, MailOutlined, UserOutlined } from '@antdv-next/icons'
import install from '@/api/install'

const props = withDefaults(defineProps<{
  installSecret: string
  frontendDebug?: boolean
  mfaRequiredDefault?: boolean
  mfaRequiredByEnv?: boolean
}>(), {
  mfaRequiredDefault: true,
  mfaRequiredByEnv: false,
})
const emit = defineEmits<{
  (e: 'installSuccess'): void
}>()
const { message } = useGlobalApp()

const router = useRouter()
const formRef = ref<FormInstance>()
const loading = ref(false)

const modelRef = reactive({
  email: '',
  username: '',
  password: '',
  mfa_required: props.mfaRequiredDefault,
})

// The lock check that reports the default may answer after the form is shown.
watch(() => props.mfaRequiredDefault, value => {
  modelRef.mfa_required = value
})

const rulesRef = reactive({
  email: [
    {
      required: true,
      type: 'email' as const,
      message: () => $gettext('Please input your E-mail!'),
    },
  ],
  username: [
    {
      required: true,
      message: () => $gettext('Please input your username!'),
    },
    {
      max: 255,
      message: () => $gettext('Username length cannot exceed 255 characters'),
    },
  ],
  password: [
    {
      required: true,
      message: () => $gettext('Please input your password!'),
    },
    {
      max: 72,
      message: () => $gettext('Password length cannot exceed 72 characters'),
    },
  ],
})

async function onSubmit() {
  await formRef.value?.validate()

  loading.value = true

  try {
    if (props.frontendDebug) {
      await new Promise(resolve => setTimeout(resolve, 300))
      message.success($gettext('Frontend debug mode: install flow completed without sending a backend request'))
      emit('installSuccess')
      return
    }

    await install.install_nginx_ui(modelRef, props.installSecret)
    message.success($gettext('Install successfully'))
    emit('installSuccess')
    await router.push('/login')
  }
  finally {
    loading.value = false
  }
}
</script>

<template>
  <AForm
    id="components-form-install"
    ref="formRef"
    :model="modelRef"
    :rules="rulesRef"
  >
    <AFormItem name="email">
      <AInput
        v-model:value="modelRef.email"
        :placeholder="$gettext('Email (*)')"
      >
        <template #prefix>
          <MailOutlined />
        </template>
      </AInput>
    </AFormItem>
    <AFormItem name="username">
      <AInput
        v-model:value="modelRef.username"
        :placeholder="$gettext('Username (*)')"
      >
        <template #prefix>
          <UserOutlined />
        </template>
      </AInput>
    </AFormItem>
    <AFormItem name="password">
      <AInputPassword
        v-model:value="modelRef.password"
        :placeholder="$gettext('Password (*)')"
      >
        <template #prefix>
          <LockOutlined />
        </template>
      </AInputPassword>
    </AFormItem>
    <AFormItem name="mfa_required">
      <AFlex align="center" justify="space-between" gap="middle">
        <span>{{ $gettext('Require MFA for all users (recommended)') }}</span>
        <ASwitch
          v-model:checked="modelRef.mfa_required"
          :disabled="mfaRequiredByEnv"
        />
      </AFlex>
      <ATypographyText type="secondary" class="mt-1 block text-xs">
        <template v-if="mfaRequiredByEnv">
          {{ $gettext('This is set by the NGINX_UI_AUTH_MFA_REQUIRED environment variable.') }}
        </template>
        <template v-else-if="modelRef.mfa_required">
          {{ $gettext('After installation, every account sets up an authenticator app at its first sign-in and gets recovery codes. You can change this later in Preference.') }}
        </template>
        <template v-else>
          {{ $gettext('Accounts without a second factor sign in with a password only, and sensitive actions are not confirmed for them. You can turn this on later in Preference.') }}
        </template>
      </ATypographyText>
    </AFormItem>
    <AFormItem>
      <AButton
        type="primary"
        block
        html-type="submit"
        :loading="loading"
        @click="onSubmit"
      >
        {{ $gettext('Install') }}
      </AButton>
    </AFormItem>
  </AForm>
</template>
