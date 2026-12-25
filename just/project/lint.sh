#!/usr/bin/env bash
# Check the texts of the interface against the code and the translations.
set -euo pipefail

texts='internal/locale/texts'
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

go tool goi18n extract -format json -outdir "${work}" internal
if ! cmp -s "${work}/active.en.json" "${texts}/active.en.json"; then
    if [[ "${1:-check}" == correct ]]; then
        cp "${work}/active.en.json" "${texts}/active.en.json"
        echo "Updated ${texts}/active.en.json."
    else
        diff -u "${texts}/active.en.json" "${work}/active.en.json" || true
        echo "Error: ${texts}/active.en.json is older than the texts in the code. Run 'just lint correct'." >&2
        exit 1
    fi
fi

# goi18n writes a translate file for each language with a missing or old text.
go tool goi18n merge -format json -outdir "${work}" "${texts}"/active.*.json
status=0
for file in "${work}"/translate.*.json; do
    [[ -e "${file}" ]] || continue
    language="${file##*/translate.}"
    echo "Error: missing or old texts in ${texts}/active.${language}:" >&2
    sed -n 's/^  "\([^"]*\)": .*/  \1/p' "${file}" >&2
    status=1
done

go test -run '^TestTranslationsKeepPlaces$' ./internal/locale || status=1
exit "${status}"
