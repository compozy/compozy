#!/usr/bin/env bash
set -euo pipefail

app=${1:?Specify the signed CompozyOS.app path.}
# Compare the entire expression. A substring check would also accept an ungrouped team clause.
policy='identifier "com.compozy.os" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] and certificate leaf[field.1.2.840.113635.100.6.1.13] and (certificate leaf[subject.OU] = "B652LX5VLB" or certificate leaf[subject.OU] = "2TRP2P2Q2A")'
expected="$(csreq -r "=designated => ${policy}" -t)"
display="$(codesign -d -r- "${app}" 2>&1)"
actual="$(sed -n '/^designated => /p' <<<"${display}")"
if [[ -z "${expected}" || "${actual}" != "${expected}" ]]; then
  echo "::error::The signed app does not have the Apple team bridge requirement." >&2
  exit 1
fi
codesign --verify --deep --strict --all-architectures "${app}"
codesign --verify --strict --all-architectures -R="${actual#designated => }" "${app}"
# Older installations accept the bridge only if Gennera signed it.
codesign --verify --strict --all-architectures -R='certificate leaf[subject.OU] = "B652LX5VLB"' "${app}"
requirement="$(<internal/macsec/daemon.requirement)"
test -n "${requirement}"
codesign --verify --strict -R="${requirement}" "${app}/Contents/Resources/runtime/compozy"
