package model

// Hash formats of the passwords in a basic auth file. See
// internal/basic_auth for which Nginx build can verify which of them.
const (
	BasicAuthHashAuto   = "auto"
	BasicAuthHashSHA512 = "sha512"
	BasicAuthHashAPR1   = "apr1"
)

// BasicAuthFile describes a password file Nginx UI manages for basic
// authentication. The users and their password hashes live only in the file
// below the Nginx configuration directory, which Nginx reads on every request,
// so they are not duplicated in the database.
type BasicAuthFile struct {
	Model
	Name string `json:"name" gorm:"not null"`
	// Slug names the file. It is fixed at creation so renaming never breaks
	// the directives that point at it.
	Slug string `json:"slug" gorm:"uniqueIndex;not null"`
	// HashFormat is the format new passwords are stored in.
	HashFormat string `json:"hash_format" gorm:"default:auto"`
}
