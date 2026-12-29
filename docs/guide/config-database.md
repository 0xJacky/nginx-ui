# Database

## Name

- Type: `string`
- Default: `database`
- Version: `>= v2.0.0-beta.37`

This option sets the name of the SQLite database of Nginx UI, without the extension. The file is stored next to
`app.ini`, by default as `database.db`.

If you change the name, Nginx UI starts with a new, empty database. Stop Nginx UI and rename the file first to keep
your data.
