import { readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, test } from 'bun:test'
import { createGettext } from 'vue3-gettext'
import languages from '../i18n.json'

interface ConfirmationDialog {
  component: string
  /** Message whose translation the dialog compares the input with. */
  word: string
  /** Messages that tell the user what to type, with the word in quotes. */
  quotingPrompts?: string[]
  /** Messages that receive the word through a placeholder, by its name. */
  placeholderPrompts?: Record<string, string>
}

// Dialogs that only accept a typed word which is itself translated.
const dialogs: ConfirmationDialog[] = [
  {
    component: 'views/certificate/components/RemoveCert.vue',
    word: 'Revoke',
    quotingPrompts: [
      'Please type "Revoke" to confirm',
      'To confirm revocation, please type "Revoke" in the field below:',
    ],
  },
  {
    component: 'views/config/components/Delete.vue',
    word: 'Delete',
    placeholderPrompts: {
      'Type %{delete} to confirm': 'delete',
    },
  },
]

const sourceDir = resolve(import.meta.dir, '../src')
const languageDir = resolve(sourceDir, 'language')

/**
 * Reads the entries the web app can look up without a context. Like the server,
 * it leaves out fuzzy and obsolete entries.
 */
function readCatalog(language: string): Record<string, string> {
  const catalog: Record<string, string> = {}
  const content = readFileSync(resolve(languageDir, `${language}.po`), 'utf8')

  for (const entry of content.split(/\r?\n\s*\n/)) {
    if (/^#,.*\bfuzzy\b/m.test(entry) || /^msgctxt /m.test(entry))
      continue

    const fields: Record<string, string> = {}
    let field = ''
    for (const line of entry.split(/\r?\n/)) {
      const match = line.match(/^(?:(msg\S+) )?(".*")\s*$/)
      if (!match)
        continue
      field = match[1] ?? field
      fields[field] = (fields[field] ?? '') + JSON.parse(match[2])
    }
    if (fields.msgid)
      catalog[fields.msgid] = fields.msgstr ?? ''
  }
  return catalog
}

/** Texts in quotes; one space next to « and » belongs to the quotes. */
function quotedTexts(text: string): string[] {
  const pattern = /["“”„]([^"“”„]*)["“”„]|[「『]([^」』]*)[」』]|«[ \u00A0\u202F]?([^»]*?)[ \u00A0\u202F]?»/g
  return Array.from(text.matchAll(pattern), match => match[1] ?? match[2] ?? match[3])
}

function findProblems(language: string, catalog: Record<string, string>): string[] {
  // The translator of the app, so untranslated messages fall back to English
  // as they do in the dialog.
  const { $gettext } = createGettext({
    availableLanguages: languages,
    defaultLanguage: language,
    translations: { [language]: catalog },
    silent: true,
  })
  const problems: string[] = []

  for (const { word, quotingPrompts = [], placeholderPrompts = {} } of dialogs) {
    const missing = [
      word,
      ...quotingPrompts,
      ...Object.keys(placeholderPrompts),
    ].filter(message => !(message in catalog))
    if (missing.length > 0) {
      problems.push(...missing.map(message => `${language}: message '${message}' is not in the catalog`))
      continue
    }

    const expected = $gettext(word)
    if (/^\s|\s$|\s{2}|[^\S ]|\p{Cf}/u.test(expected))
      problems.push(`${language}: the word ${JSON.stringify(expected)} has spaces or invisible characters that the user cannot see`)

    for (const message of quotingPrompts) {
      const prompt = $gettext(message)
      const quoted = quotedTexts(prompt)
      if (quoted.length !== 1 || quoted[0] !== expected)
        problems.push(`${language}: message '${message}' must quote exactly "${expected}", but reads: ${prompt}`)
    }

    for (const [message, placeholder] of Object.entries(placeholderPrompts)) {
      const prompt = $gettext(message)
      if (!prompt.includes(`%{${placeholder}}`))
        problems.push(`${language}: message '${message}' must contain %{${placeholder}}, which becomes "${expected}", but reads: ${prompt}`)
    }
  }
  return problems
}

describe('confirmation words', () => {
  test('every language of the app has a catalog', () => {
    const catalogs = readdirSync(languageDir)
      .filter(name => name.endsWith('.po'))
      .map(name => name.slice(0, -'.po'.length))
    expect(catalogs.sort()).toEqual(Object.keys(languages).sort())
  })

  test.each(dialogs)('$component still uses the checked messages', ({ component, word, quotingPrompts = [], placeholderPrompts = {} }) => {
    const source = readFileSync(resolve(sourceDir, component), 'utf8')
    const unused = [
      word,
      ...quotingPrompts,
      ...Object.keys(placeholderPrompts),
    ].filter(message => !source.includes(`$gettext('${message}'`))
    expect(unused).toEqual([])
  })

  test.each(Object.keys(languages))('the prompts in %s name the word the dialog accepts', language => {
    expect(findProblems(language, readCatalog(language))).toEqual([])
  })
})
