package deploy

import "context"

// localeKey is the context key of the UI language of the person who
// triggered a deploy request. The key is unexported so another package
// cannot overwrite it by accident.
type localeKey struct{}

// WithLocale returns a context that carries locale to the target source.
func WithLocale(ctx context.Context, locale string) context.Context {
	return context.WithValue(ctx, localeKey{}, locale)
}

// LocaleFromContext returns the UI language carried by ctx, empty when none
// was set. An empty value means the plugin falls back to English.
func LocaleFromContext(ctx context.Context) string {
	locale, _ := ctx.Value(localeKey{}).(string)
	return locale
}
