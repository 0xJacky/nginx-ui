import i18n from '../../../i18n.json'

// Mapping from BCP-47 language tags to supported project language codes
const LOCALE_MAP: Record<string, string> = {
  // Chinese variants
  'zh': 'zh_CN',
  'zh-hans': 'zh_CN',
  'zh-hant': 'zh_TW',
  'zh-cn': 'zh_CN',
  'zh-sg': 'zh_CN',
  'zh-my': 'zh_CN',
  'zh-tw': 'zh_TW',
  'zh-hk': 'zh_TW',
  'zh-mo': 'zh_TW',
  // Other supported languages
  'ar': 'ar',
  'de': 'de_DE',
  'en': 'en',
  'es': 'es',
  'fr': 'fr_FR',
  'it': 'it_IT',
  'ja': 'ja_JP',
  'ko': 'ko_KR',
  'pt': 'pt_PT',
  'ru': 'ru_RU',
  'sv': 'sv_SE',
  'tr': 'tr_TR',
  'uk': 'uk_UA',
  'vi': 'vi_VN',
}

const SUPPORTED_LANGUAGES = Object.keys(i18n)

// Subtags that select the Traditional Chinese catalog.
const TRADITIONAL_CHINESE_SUBTAGS = new Set(['hant', 'tw', 'hk', 'mo'])

interface ParsedLocale {
  base: string
  full: string
}

/**
 * Parse a locale string into its base language and normalized full tag.
 * Falls back to simple string splitting if Intl.Locale is unavailable.
 */
function parseLocale(locale: string): ParsedLocale {
  const normalized = locale.toLowerCase().replace(/_/g, '-').trim()

  try {
    const intlLocale = new Intl.Locale(normalized)
    return {
      base: intlLocale.language.toLowerCase(),
      full: normalized,
    }
  }
  catch {
    const parts = normalized.split('-')
    return {
      base: parts[0] || normalized,
      full: normalized,
    }
  }
}

/**
 * Canonicalize any locale tag to one of the supported project language codes.
 * BCP-47 values such as zh-CN, zh-Hans or en-US and region variants resolve to
 * the catalog code they map to; unknown or empty values return an empty string.
 */
export function normalizeLanguageCode(locale?: string | null): string {
  if (!locale || typeof locale !== 'string')
    return ''

  const raw = locale.trim()
  if (!raw)
    return ''

  // An exact catalog code such as zh_CN must survive the BCP-47 lowercasing.
  const exactMatch = SUPPORTED_LANGUAGES.find(code => code.toLowerCase() === raw.toLowerCase())
  if (exactMatch)
    return exactMatch

  const { base, full } = parseLocale(raw)

  // Prefer full locale match (e.g. zh-Hans, zh-TW, en-US region variants)
  if (LOCALE_MAP[full])
    return LOCALE_MAP[full]

  // Chinese variants need their subtags: the bare base zh cannot tell the two
  // catalogs apart. A Traditional script or region subtag resolves to zh_TW;
  // zh-Hans-CN and any other simplification stay zh_CN.
  if (base === 'zh') {
    const subtags = full.split('-').slice(1)
    return subtags.some(subtag => TRADITIONAL_CHINESE_SUBTAGS.has(subtag))
      ? 'zh_TW'
      : 'zh_CN'
  }

  // Fall back to base language match (e.g. pt-BR -> pt_PT)
  if (LOCALE_MAP[base])
    return LOCALE_MAP[base]

  // Last resort: accept a supported catalog that shares the base language,
  // such as a direct fr_FR lookup for the tag fr-FR.
  return SUPPORTED_LANGUAGES.find(code =>
    code.toLowerCase() === base || code.toLowerCase().startsWith(`${base}_`),
  ) ?? ''
}

/**
 * Detect the best matching supported language from the browser preferences.
 * Returns an empty string if no supported language matches.
 */
export function getBrowserLanguage(): string {
  const candidates = [
    navigator.language,
    ...(navigator.languages || []),
  ].filter(Boolean) as string[]

  // Reuse the canonical resolver so first-run detection handles the same tags
  // as every stored or backend-provided value, including zh-Hant-TW/HK.
  for (const candidate of candidates) {
    const normalized = normalizeLanguageCode(candidate)
    if (normalized)
      return normalized
  }

  return ''
}
