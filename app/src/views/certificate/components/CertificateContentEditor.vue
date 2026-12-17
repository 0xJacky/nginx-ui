<script setup lang="ts">
import type { Cert } from '@/api/cert'
import { CopyOutlined, FileZipOutlined, InboxOutlined } from '@antdv-next/icons'
import { message } from 'antdv-next'
import certApi from '@/api/cert'
import config from '@/api/config'
import CodeEditor from '@/components/CodeEditor'
import { copyText } from '@/lib/helper'
import CertificateFileUpload from './CertificateFileUpload.vue'

interface Props {
  data: Cert
  errors?: Record<string, string>
  readonly: boolean
}

defineProps<Props>()

// Use defineModel for two-way binding
const data = defineModel<Cert>('data', { required: true })

// Lazy load nginx config base path
const nginxBasePath = ref<string>('')
const basePathLoaded = ref(false)

async function loadNginxBasePath() {
  if (basePathLoaded.value)
    return

  try {
    const res = await config.get_base_path()
    nginxBasePath.value = res.base_path
    basePathLoaded.value = true
  }
  catch (error) {
    console.error('Failed to load nginx base path:', error)
    message.warning($gettext('Failed to load nginx configuration path'))
  }
}

// Generate slug from name or filename
function generateSlug(text: string): string {
  let result = text
    .toLowerCase()
    .replace(/\s+/g, '_') // Replace spaces with underscores
    .replace(/[^a-z0-9_./-]/g, '') // Remove invalid characters

  // Remove leading dots
  while (result.startsWith('.')) {
    result = result.slice(1)
  }

  // Remove trailing dots
  while (result.endsWith('.')) {
    result = result.slice(0, -1)
  }

  return result
}

// Auto-generate certificate paths and name
async function autoGeneratePaths(fileName: string, _type: 'certificate' | 'key') {
  // Only generate paths in add mode
  if (data.value.id)
    return

  await loadNginxBasePath()

  if (!nginxBasePath.value)
    return

  // Extract base name from filename (remove extension)
  const baseName = fileName.replace(/\.(crt|pem|cer|cert|key|private)$/i, '')

  // Auto-fill name if empty
  if (!data.value.name) {
    data.value.name = baseName
  }

  // Generate directory name from cert name or filename
  const slug = data.value.name
    ? generateSlug(data.value.name)
    : generateSlug(baseName)

  if (!slug)
    return

  const certDir = `${nginxBasePath.value}/ssl/${slug}`

  // Auto-fill certificate path if empty
  if (!data.value.ssl_certificate_path) {
    data.value.ssl_certificate_path = `${certDir}/fullchain.cer`
  }

  // Auto-fill key path if empty
  if (!data.value.ssl_certificate_key_path) {
    data.value.ssl_certificate_key_path = `${certDir}/private.key`
  }
}

async function copyToClipboard(text: string, label: string) {
  if (!text) {
    message.warning($gettext('Nothing to copy'))
    return
  }
  try {
    await copyText(text)
    message.success($gettext(`{label} copied to clipboard`).replace('{label}', label))
  }
  catch (error) {
    console.error(error)
    message.error($gettext('Failed to copy to clipboard'))
  }
}

// ZIP archive import
const archiveInput = useTemplateRef<HTMLInputElement>('archiveInput')
const isImportingArchive = ref(false)
const maxArchiveSize = 5 * 1024 * 1024

function isZipFile(file: File) {
  return file.name.toLowerCase().endsWith('.zip')
}

async function importArchive(file: File) {
  if (file.size > maxArchiveSize) {
    message.error($gettext('File size cannot exceed 5MB'))
    return
  }

  isImportingArchive.value = true
  try {
    const archive = await certApi.parse_archive(file)
    data.value.ssl_certificate = archive.ssl_certificate
    data.value.ssl_certificate_key = archive.ssl_certificate_key
    await autoGeneratePaths(archive.name || file.name.replace(/\.zip$/i, ''), 'certificate')

    message.success($gettext('Imported %{cert} and %{key} from the archive', {
      cert: archive.certificate_file_name,
      key: archive.private_key_file_name,
    }))
    if (archive.chain_completed_from_zip)
      message.info($gettext('Intermediate certificates from the archive were appended to build the full chain'))
  }
  catch (error) {
    // The HTTP interceptor already shows the translated backend error
    console.error('Certificate archive import error:', error)
  }
  finally {
    isImportingArchive.value = false
  }
}

function handleArchiveSelect(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file)
    importArchive(file)
  // Reset input value to allow selecting the same file again
  input.value = ''
}

// Drag and drop state
const isDragOverCert = ref(false)
const isDragOverKey = ref(false)

// Handle certificate file upload
function handleCertificateUpload(content: string, fileName?: string) {
  data.value.ssl_certificate = content

  // Auto-generate paths if in add mode
  if (fileName) {
    autoGeneratePaths(fileName, 'certificate')
  }
}

// Handle private key file upload
function handlePrivateKeyUpload(content: string, fileName?: string) {
  data.value.ssl_certificate_key = content

  // Auto-generate paths if in add mode
  if (fileName) {
    autoGeneratePaths(fileName, 'key')
  }
}

// Drag and drop handlers
function handleDragEnter(e: DragEvent, type: 'certificate' | 'key') {
  e.preventDefault()
  if (type === 'certificate') {
    isDragOverCert.value = true
  }
  else {
    isDragOverKey.value = true
  }
}

function handleDragOver(e: DragEvent) {
  e.preventDefault()
}

function handleDragLeave(e: DragEvent, type: 'certificate' | 'key') {
  e.preventDefault()
  // Only set to false if leaving the component entirely
  const currentTarget = e.currentTarget as HTMLElement
  const relatedTarget = e.relatedTarget as Node
  if (!currentTarget?.contains(relatedTarget)) {
    if (type === 'certificate') {
      isDragOverCert.value = false
    }
    else {
      isDragOverKey.value = false
    }
  }
}

function handleDrop(e: DragEvent, type: 'certificate' | 'key') {
  e.preventDefault()
  if (type === 'certificate') {
    isDragOverCert.value = false
  }
  else {
    isDragOverKey.value = false
  }

  const files = [
    ...e.dataTransfer?.files || [],
  ]
  if (files.length > 0) {
    const file = files[0]
    if (isZipFile(file)) {
      importArchive(file)
      return
    }

    const reader = new FileReader()
    reader.onload = e => {
      const content = e.target?.result as string
      if (type === 'certificate') {
        handleCertificateUpload(content, file.name)
      }
      else {
        handlePrivateKeyUpload(content, file.name)
      }
    }
    reader.readAsText(file)
  }
}
</script>

<template>
  <div class="certificate-content-editor">
    <div v-if="!readonly" class="archive-import">
      <input
        ref="archiveInput"
        type="file"
        accept=".zip,application/zip"
        class="hidden"
        @change="handleArchiveSelect"
      >
      <AButton
        :loading="isImportingArchive"
        @click="archiveInput?.click()"
      >
        <template #icon>
          <FileZipOutlined />
        </template>
        {{ $gettext('Import from ZIP') }}
      </AButton>
      <span class="hint-text">
        {{ $gettext('Fills both the certificate and the private key from a downloaded certificate archive') }}
      </span>
    </div>

    <!-- SSL Certificate Content -->
    <ACard size="small" class="content-card" :title="$gettext('SSL Certificate Content')">
      <template #extra>
        <AButton
          v-if="data.ssl_certificate"
          type="text"
          size="small"
          @click="copyToClipboard(data.ssl_certificate, $gettext('SSL Certificate Content'))"
        >
          <CopyOutlined />
        </AButton>
      </template>
      <AFormItem
        :validate-status="errors?.ssl_certificate ? 'error' : ''"
        :help="errors?.ssl_certificate === 'certificate'
          ? $gettext('The input is not a SSL Certificate') : ''"
      >
        <!-- Certificate File Upload -->
        <CertificateFileUpload
          v-if="!readonly"
          type="certificate"
          @upload="(content, fileName) => handleCertificateUpload(content, fileName)"
        />

        <div
          v-if="!readonly"
          class="code-editor-container"
          @dragenter.prevent="(e) => handleDragEnter(e, 'certificate')"
          @dragover.prevent="handleDragOver"
          @dragleave.prevent="(e) => handleDragLeave(e, 'certificate')"
          @drop.prevent="(e) => handleDrop(e, 'certificate')"
        >
          <CodeEditor
            v-model:content="data.ssl_certificate"
            default-height="300px"
            :readonly="readonly"
            disable-code-completion
            :placeholder="$gettext('Leave blank will not change anything')"
          />
          <div
            v-if="isDragOverCert"
            class="drag-overlay"
          >
            <div class="drag-content">
              <InboxOutlined class="drag-icon" />
              <p>{{ $gettext('Drop certificate file here') }}</p>
            </div>
          </div>
        </div>
        <CodeEditor
          v-else
          v-model:content="data.ssl_certificate"
          default-height="300px"
          :readonly="readonly"
          disable-code-completion
          :placeholder="$gettext('Leave blank will not change anything')"
        />
      </AFormItem>
    </ACard>

    <!-- SSL Certificate Key Content -->
    <ACard size="small" class="content-card" :title="$gettext('SSL Certificate Key Content')">
      <template #extra>
        <AButton
          v-if="data.ssl_certificate_key"
          type="text"
          size="small"
          @click="copyToClipboard(data.ssl_certificate_key, $gettext('SSL Certificate Key Content'))"
        >
          <CopyOutlined />
        </AButton>
      </template>
      <AFormItem
        :validate-status="errors?.ssl_certificate_key ? 'error' : ''"
        :help="errors?.ssl_certificate_key === 'privatekey'
          ? $gettext('The input is not a SSL Certificate Key') : ''"
      >
        <!-- Private Key File Upload -->
        <CertificateFileUpload
          v-if="!readonly"
          type="key"
          @upload="(content, fileName) => handlePrivateKeyUpload(content, fileName)"
        />

        <div
          v-if="!readonly"
          class="code-editor-container"
          @dragenter.prevent="(e) => handleDragEnter(e, 'key')"
          @dragover.prevent="handleDragOver"
          @dragleave.prevent="(e) => handleDragLeave(e, 'key')"
          @drop.prevent="(e) => handleDrop(e, 'key')"
        >
          <CodeEditor
            v-model:content="data.ssl_certificate_key"
            default-height="300px"
            :readonly="readonly"
            disable-code-completion
            :placeholder="$gettext('Leave blank will not change anything')"
          />
          <div
            v-if="isDragOverKey"
            class="drag-overlay"
          >
            <div class="drag-content">
              <InboxOutlined class="drag-icon" />
              <p>{{ $gettext('Drop private key file here') }}</p>
            </div>
          </div>
        </div>
        <CodeEditor
          v-else
          v-model:content="data.ssl_certificate_key"
          default-height="300px"
          :readonly="readonly"
          disable-code-completion
          :placeholder="$gettext('Leave blank will not change anything')"
        />
      </AFormItem>
    </ACard>
  </div>
</template>

<style scoped lang="less">
.certificate-content-editor {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;

  .archive-import {
    grid-column: 1 / -1;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;

    .hint-text {
      font-size: 14px;
      color: rgba(0, 0, 0, 0.45);
    }
  }

  .content-card :deep(.ant-card-body) {
    padding: 12px;
  }

  .content-card :deep(.ant-form-item) {
    margin-bottom: 0;
  }

  .code-editor-container {
    position: relative;

    .drag-overlay {
      position: absolute;
      top: 0;
      left: 0;
      right: 0;
      bottom: 0;
      background-color: rgba(24, 144, 255, 0.1);
      border: 2px dashed #1890ff;
      border-radius: 6px;
      display: flex;
      align-items: center;
      justify-content: center;
      z-index: 10;

      .drag-content {
        text-align: center;
        color: #1890ff;

        .drag-icon {
          font-size: 48px;
          margin-bottom: 16px;
          display: block;
        }

        p {
          font-size: 16px;
          margin: 0;
          font-weight: 500;
        }
      }
    }
  }
}

@media (max-width: 991px) {
  .certificate-content-editor {
    grid-template-columns: 1fr;
  }
}

// 暗夜模式适配
.dark {
  .certificate-content-editor {
    .archive-import .hint-text {
      color: rgba(255, 255, 255, 0.45);
    }

    .code-editor-container {
      .drag-overlay {
        background-color: rgba(64, 169, 255, 0.15);
        border-color: #177ddc;

        .drag-content {
          color: #40a9ff;

          p {
            color: #40a9ff;
          }
        }
      }
    }
  }
}
</style>
