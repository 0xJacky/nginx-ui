# Translation Development Guide

## Contribute Translations

Translations are contributed through GitHub pull requests. Weblate is no longer used: changes made on weblate.nginxui.com do not reach Nginx UI.

### Improve an Existing Language

1. Fork the [repository](https://github.com/0xJacky/nginx-ui) and create a branch from `dev`
2. Edit `app/src/language/<locale>.po`, for example `app/src/language/fr_FR.po`. Keep placeholders such as `%{name}` unchanged
3. Open a pull request against the `dev` branch

### Add a New Language

1. Add the language code and its short label to `app/i18n.json`
2. Run `bun install` in the repository root, then `bun run gettext:extract` in `app`. This requires [Bun](https://bun.sh) and GNU gettext, and creates `app/src/language/<locale>.po` and updates `app/src/language/LINGUAS`
3. Add the language to the mappings in `app/src/lib/helper/i18n.ts` (browser language), `app/src/lib/helper/dayjsLocale.ts` (dates) and `app/src/composables/useGeoTranslation.ts` (country names)
4. Translate the new file and open a pull request against the `dev` branch

## Local Translation Environment

For developers working on translations locally, we recommend using the i18n-gettext VSCode extension.

**Extension Details:**
- Documentation: [GitHub Repository](https://github.com/akinoccc/i18n-gettext)
- VSCode Marketplace: [i18n-gettext Extension](https://marketplace.visualstudio.com/items?itemName=akino.i18n-gettext)

This extension offers AI-powered translation capabilities with high-quality output and support for additional scoring models to validate translations.

## Translation Workflow for Developers

After making code changes that affect translatable content, run these commands to update translation templates:

```bash
# Generate Go i18n files
go generate

# Extract translatable strings from the frontend
cd app
bun run gettext:extract
```

After changing backend errors, always commit the regenerated files in `app/src/constants/errors`, because CI fails when they are out of date. `go generate ./cmd/errdef` in the project root updates only these files.

This process ensures all new translatable content is properly added to the translation system.