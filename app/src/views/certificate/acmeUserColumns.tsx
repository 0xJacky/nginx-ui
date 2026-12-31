import type { CustomRenderArgs, StdTableColumn } from '@uozi-admin/curd'
import type { EabKey } from './acmeUserEab'
import type { AcmeUser } from '@/api/acme_user'
import { datetimeRender } from '@uozi-admin/curd'
import { Alert, Button, InputPassword, Tag } from 'antdv-next'
import acmeUser from '@/api/acme_user'
import { PROTECTED_VALUE_PLACEHOLDER } from '@/api/settings'
import { SensitiveInput } from '@/components/SensitiveString'
import { CA_SERVER_OPTIONS } from '@/constants/acme'
import { clearEab, eabState, rememberRevealedEab } from './acmeUserEab'

function renderEabInput(formData: AcmeUser, key: EabKey) {
  return (
    <InputPassword
      value={formData[key] === PROTECTED_VALUE_PLACEHOLDER
        ? ''
        : formData[key]}
      {...{
        'onUpdate:value': (value: string) => {
          formData[key] = value
        },
      }}
      placeholder={$gettext('Leave blank if not required by your ACME provider')}
    />
  )
}

/** Says above the first field what happens to the stored credentials at the new CA. */
function renderEabNotice(formData: AcmeUser, state: 'required' | 'cleared') {
  if (state === 'cleared') {
    return (
      <Alert
        class="mb-2"
        type="info"
        showIcon
        title={$gettext('The stored EAB credentials will be cleared when you save.')}
      />
    )
  }
  return (
    <Alert
      class="mb-2"
      type="warning"
      showIcon
      title={$gettext('The stored EAB credentials belong to the previous CA. Enter the credentials of the new CA, or clear the stored ones if it does not need any.')}
      action={<Button size="small" onClick={() => clearEab(formData)}>{$gettext('Clear')}</Button>}
    />
  )
}

function renderEabField(
  context: { formData: AcmeUser, mode?: 'edit' | 'add' },
  key: EabKey,
) {
  const { formData } = context
  if (formData[key] === undefined)
    formData[key] = ''

  // A user being added has nothing stored to reveal yet.
  if (context.mode !== 'edit' && !formData.id)
    return renderEabInput(formData, key)

  // The stored credentials are not used at another CA, so there is nothing to
  // keep or reveal once the CA directory changes.
  const state = formData.id
    ? eabState(formData)
    : 'kept'
  if (state !== 'kept') {
    return (
      <div>
        {key === 'eab_key_id' && state !== 'replaced' && renderEabNotice(formData, state)}
        {renderEabInput(formData, key)}
      </div>
    )
  }

  // An existing ACME user may store EAB credentials. The server answers them
  // as the redaction sentinel and reveals them after 2FA; saving the sentinel
  // back, or a blank value, keeps what is stored.
  // Keyed by the user: every stored credential comes back as the same
  // redacted value, so only the key shows the form moved to another user.
  return (
    <SensitiveInput
      key={formData.id}
      modelValue={formData[key]}
      {...{
        'onUpdate:modelValue': (value: string) => {
          formData[key] = value
        },
      }}
      placeholder={$gettext('Leave blank for no change')}
      resolve={() => acmeUser.getEab(formData.id).then(credentials => {
        rememberRevealedEab(formData, key, credentials[key])
        return credentials[key]
      })}
    />
  )
}

export function acmeUserColumns(): StdTableColumn[] {
  return [
    {
      title: () => $gettext('Name'),
      dataIndex: 'name',
      sorter: true,
      pure: true,
      edit: {
        type: 'input',
        formItem: {
          required: true,
        },
      },
      search: true,
    },
    {
      title: () => $gettext('Email'),
      dataIndex: 'email',
      sorter: true,
      pure: true,
      edit: {
        type: 'input',
        formItem: {
          required: true,
        },
      },
    },
    {
      title: () => $gettext('CA Dir'),
      dataIndex: 'ca_dir',
      hiddenInTable: true,
      sorter: true,
      pure: true,
      edit: {
        type: 'autoComplete',
        autoComplete: {
          placeholder: $gettext('Select or enter a CA directory URL'),
          allowClear: true,
          options: CA_SERVER_OPTIONS,
        },
        hint: $gettext('Select a predefined CA directory or enter a custom one. Leave blank to use the default CA directory.'),
      },
    },
    {
      title: () => $gettext('Proxy'),
      dataIndex: 'proxy',
      hiddenInTable: true,
      edit: {
        type: 'input',
        hint: $gettext('Register a user or use this account to issue a certificate through an HTTP proxy.'),
        input: {
          placeholder: $gettext('Leave blank if you don\'t need this.'),
        },
      },
    },
    {
      title: () => $gettext('Status'),
      dataIndex: ['registration', 'body', 'status'],
      customRender: ({ text }: CustomRenderArgs) => {
        if (text === 'valid')
          return <Tag color="green">{$gettext('Valid')}</Tag>

        return <Tag color="red">{$gettext('Invalid')}</Tag>
      },
      sorter: true,
      pure: true,
    },
    {
      title: () => $gettext('EAB Key ID'),
      dataIndex: 'eab_key_id',
      hiddenInTable: true,
      edit: {
        type: (context: { formData: AcmeUser, mode?: 'edit' | 'add' }) => renderEabField(context, 'eab_key_id'),
        hint: $gettext('External Account Binding Key ID (optional). Required for some ACME providers like ZeroSSL.'),
      },
      hiddenInDetail: true,
    },
    {
      title: () => $gettext('EAB HMAC Key'),
      dataIndex: 'eab_hmac_key',
      hiddenInTable: true,
      edit: {
        type: (context: { formData: AcmeUser, mode?: 'edit' | 'add' }) => renderEabField(context, 'eab_hmac_key'),
        hint: $gettext('External Account Binding HMAC Key (optional). Should be in Base64 URL encoding format.'),
      },
      hiddenInDetail: true,
    },
    {
      title: () => $gettext('Register On Startup'),
      dataIndex: 'register_on_startup',
      hiddenInTable: true,
      hiddenInDetail: true,
      edit: {
        type: 'switch',
        hint: $gettext('When Enabled, Nginx UI will automatically re-register users upon startup. '
          + 'Generally, do not enable this unless you are in a dev environment and using Pebble as CA.'),
      },
    },
    {
      title: () => $gettext('Updated at'),
      dataIndex: 'updated_at',
      customRender: datetimeRender,
      sorter: true,
      pure: true,
    },
    {
      title: () => $gettext('Actions'),
      dataIndex: 'actions',
      fixed: 'right',
    },
  ]
}
