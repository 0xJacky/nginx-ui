import type { CustomRenderArgs } from '@uozi-admin/curd'
import type { PropType } from 'vue'
import type { CosyError } from '@/lib/http/types'
import { defineComponent, ref } from 'vue'
import { NotificationTypeT } from '@/constants'
import { localizeRemovedMessage } from '@/lib/helper/removedMessage'
import { translateError } from '@/lib/http/error'

function parseResponsePayload(response: string | object): string | object {
  if (typeof response !== 'string') {
    return response
  }

  try {
    return JSON.parse(response) as object
  }
  catch {
    return response
  }
}

// Helper function to parse and translate error
async function parseError(response: string): Promise<string | null> {
  try {
    const errorData = JSON.parse(response) as CosyError
    if (errorData.scope && errorData.code) {
      return await translateError(errorData)
    }
  }
  catch {
  }
  return null
}

// Create a component for error details to properly handle async translation
const ErrorDetails = defineComponent({
  props: {
    response: {
      type: [String, Object] as PropType<string | object>,
      required: true,
    },
  },
  setup(props) {
    const translatedError = ref<string>('')
    const isLoading = ref(true)

    const responseString = typeof props.response === 'string'
      ? props.response
      : JSON.stringify(props.response)

    parseError(responseString).then(result => {
      if (result) {
        translatedError.value = localizeRemovedMessage(result)
      }
      isLoading.value = false
    })

    return () => {
      const parsedResponse = parseResponsePayload(props.response)

      return (
        <div class="mt-2">
          {translatedError.value && (
            <div class="text-red-500 font-medium mb-2">
              {translatedError.value}
            </div>
          )}

          {isLoading.value && (
            <div class="text-gray-500 text-sm mb-2">
              {$gettext('Translating error...')}
            </div>
          )}

          <details class="mt-2">
            <summary class="cursor-pointer text-sm text-gray-600 hover:text-gray-800">
              {$gettext('Error details')}
            </summary>
            <pre class="mt-2 p-2 bg-gray-100 rounded text-xs overflow-hidden whitespace-pre-wrap break-words max-w-full">
              {typeof parsedResponse === 'string'
                ? parsedResponse
                : JSON.stringify(parsedResponse, null, 2)}
            </pre>
          </details>
        </div>
      )
    }
  },
})

// A node also answers a change it accepted, so only the other notifications
// carry a response that explains an error.
function responseIsNoError(type: NotificationTypeT) {
  return type === NotificationTypeT.Success || type === NotificationTypeT.Info
}

export function detailRender(args: Pick<CustomRenderArgs, 'record' | 'text'>) {
  try {
    return (
      <div>
        <div>
          {localizeRemovedMessage($gettext(args.record.content, args.record.details))}
        </div>
        {args.record.details?.response && !responseIsNoError(args.record.type) && (
          <div>
            <ErrorDetails response={args.record.details.response} />
          </div>
        )}
      </div>
    )
  }
  catch {
    return args.text
  }
}
