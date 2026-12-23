# Translating Parkland

Parkland's own texts are written in English in the page (`t("…")`); every
other language is one file under
[`locales/`](locales/). Adding a
language is adding that file: Go and the page pick it up by its name, no
other file changes.

## Add a language

1. Copy `locales/zh.js` to
   `locales/<code>.js`, where `<code>` is the language
   tag you want in the settings and in `FPM_LANG` (for example `pt-BR`,
   `de`, `tr`; `zh` is taken).
2. Translate the values of the default-exported table. The keys are the
   English source strings: do not change them. Translate the route reasons
   under `export const reasons` too (or leave entries out).
3. Fill in the file's meta line (the language's own name, shown in the
   settings):

   ```js
   export const meta = { name: "Português (Brasil)" };
   ```

   Optional per-language settings in `meta`: `listSeparator` (how list items
   are joined, default `", "`; Chinese uses `"、"`) and `sentenceSpace`
   (`""` for languages that do not put a space between sentences, default
   `" "`).
4. Leave untranslated entries out rather than copying the English: the page
   falls back to English and logs a warning in the console. A file may be
   partial; `zh.js` is the only one that has to be complete.

## Rules

- Keep the `{0}`, `{1}`… placeholders exactly: the same numbers as in the
  English key, in any order.
- Do not end a label in an ellipsis (`…` or `...`).
- Do not translate technical terms and names: `override`, `manifest`,
  `flatpark-spawn`, `rpak`, permission names
  (`--socket=x11`, `org.freedesktop.Flatpak`, …), and product names.
  `remote` and `runtime` stay too unless the language has settled words
  for them (`zh.js` has 软件源 and 运行时).
- App data (names, summaries, descriptions from an app's metainfo) is not
  in these files: the app ships its own translations, and Parkland shows the
  one matching the UI language.
- AI-drafted translations are welcome, but a native speaker must review the
  whole file and actually run Parkland in that language before a PR.

## Try it and check coverage

- See the page in your language without changing any setting:
  `FPM_LANG=pt-BR` in the environment (it overrides the system locale).
- Build and run (see the `Makefile`): `make test` runs the Go tests
  (including the i18n ones, which cover every `locales/*.js`); `make gui`
  builds the window in a podman container (`dist/org.flatpark.Parkland`),
  and `make swap` puts that binary into the local user Flatpak so
  `FPM_LANG=pt-BR flatpak run org.flatpark.Parkland` shows it. `make build`
  builds the windowless binary (`--dump`).
- Coverage and the missing entries of every language:

  ```sh
  go test ./internal/gui -run TestI18nCoverage -v
  ```

  `TestI18n` fails on a key that is not an English source string, a
  placeholder mismatch, or a missing `meta.name`.
