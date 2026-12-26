#!/bin/sh
set -eu

# Parse the complete download before any command can modify this computer.
{
RELEASE_REPO="compozy/compozy"
COSIGN_VERSION="v3.1.3"
COSIGN_BASE_URL="https://github.com/sigstore/cosign/releases/download/${COSIGN_VERSION}"
COSIGN_CERT_IDENTITY_REGEXP='^https://github\.com/compozy/compozy/\.github/workflows/release\.yml@refs/heads/main$'
COSIGN_CERT_OIDC_ISSUER="https://token.actions.githubusercontent.com"
VERSION="${COMPOZY_VERSION:-__COMPOZY_PINNED_VERSION__}"
VERSION_EXPLICIT="false"
INSTALL_DIR="${COMPOZY_INSTALL_DIR:-}"
SKIP_BOOTSTRAP="false"
DRY_RUN="false"
COSIGN_BIN=""
COSIGN_NAME=""
COSIGN_SHA256=""

if [ "${COMPOZY_VERSION:-}" != "" ]; then
  VERSION_EXPLICIT="true"
fi

case "${COMPOZY_SKIP_BOOTSTRAP:-}" in
  ""|0|[Ff][Aa][Ll][Ss][Ee]|[Nn][Oo]) ;;
  *) SKIP_BOOTSTRAP="true" ;;
esac

# Respect the caller's message locale without changing the environment of child commands.
case "${COMPOZY_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}}" in
  pt|pt[_-]*|pt.*|pt@*|PT|PT[_-]*|PT.*|PT@*) installer_language=pt-BR ;;
  *) installer_language=en ;;
esac

usage() {
  if [ "$installer_language" = pt-BR ]; then
    cat <<'USAGE_PT'
Instalador do CompozyOS

Uso:
  curl -fsSL https://compozy.com/install.sh | sh
  curl -fsSL https://compozy.com/install.sh | sh -s -- [opções]

Opções:
  --version vX.Y.Z      Instala uma versão específica no lugar de __COMPOZY_PINNED_VERSION__.
  --dir PATH            Instala o compozy em PATH.
  --skip-bootstrap      Instala somente o binário. Não executa compozy install.
  --dry-run             Mostra o plano de instalação sem gravar arquivos.
  -h, --help            Mostra esta ajuda.

Variáveis de ambiente:
  COMPOZY_LANG              Define o idioma das mensagens (en ou pt-BR).
  COMPOZY_VERSION           Equivale a --version.
  COMPOZY_INSTALL_DIR       Equivale a --dir.
  COMPOZY_SKIP_BOOTSTRAP=1  Equivale a --skip-bootstrap.

Requisitos:
  curl, tar, awk, sed, find e sha256sum ou shasum.
  O instalador usa o cosign v3 local se a versão for compatível.
  Caso contrário, baixa uma versão específica do verificador para uso temporário.
USAGE_PT
    return
  fi
  cat <<'USAGE'
CompozyOS installer

Usage:
  curl -fsSL https://compozy.com/install.sh | sh
  curl -fsSL https://compozy.com/install.sh | sh -s -- [options]

Options:
  --version vX.Y.Z      Install a specific release tag instead of __COMPOZY_PINNED_VERSION__.
  --dir PATH            Install compozy into PATH.
  --skip-bootstrap      Install the binary only; do not run compozy install.
  --dry-run             Print the resolved install plan without writing files.
  -h, --help            Show this help.

Environment:
  COMPOZY_LANG              Select the message language (en or pt-BR).
  COMPOZY_VERSION           Same as --version.
  COMPOZY_INSTALL_DIR       Same as --dir.
  COMPOZY_SKIP_BOOTSTRAP=1  Same as --skip-bootstrap.

Requires:
  curl, tar, awk, sed, find, and sha256sum or shasum.
  Uses compatible local cosign v3 when available; otherwise downloads a pinned temporary cosign verifier.
USAGE
}

log() {
  if [ "$installer_language" = pt-BR ] && [ "$#" -gt 1 ]; then
    set -- "$2"
  else
    set -- "$1"
  fi
  printf '%s\n' "$*"
}

fail() {
  if [ "$installer_language" = pt-BR ]; then
    printf 'instalador do compozy: %s\n' "$2" >&2
    exit 1
  fi
  set -- "$1"
  printf 'compozy installer: %s\n' "$*" >&2
  exit 1
}

verify_file_sha256() {
  file_path="$1"
  expected_sha="$2"
  label="$3"

  if [ "$CHECKSUM_CMD" = "sha256sum" ]; then
    actual_sha="$(sha256sum "$file_path" | awk '{ print $1 }')"
  else
    actual_sha="$(shasum -a 256 "$file_path" | awk '{ print $1 }')"
  fi

  [ "$actual_sha" = "$expected_sha" ] || fail "${label} checksum mismatch" "A soma de verificação do verificador cosign não confere."
}

download() {
  if [ -t 2 ]; then
    progress=--progress-bar
  else
    progress=-sS
  fi
  curl -fL --retry 3 --connect-timeout 15 --speed-limit 1024 --speed-time 60 "$progress" "$1" -o "$2" ||
    fail "Cannot download $3 from $1." "Não foi possível baixar $3 de $1."
}

resolve_cosign() {
  if command -v cosign >/dev/null 2>&1; then
    candidate_cosign="$(command -v cosign)"
    git_version=""
    if candidate_version="$("$candidate_cosign" version 2>/dev/null)"; then
      git_version="$(printf '%s\n' "$candidate_version" | awk '$1 == "GitVersion:" { print $2; exit }')"
    fi
    case "${git_version#v}" in
      3.[0-9]*)
        COSIGN_BIN="$candidate_cosign"
        log "using compatible local cosign v3 at ${COSIGN_BIN}" "O instalador usará o cosign v3 compatível em ${COSIGN_BIN}."
        return
        ;;
      [0-9]*)
        log "local cosign at ${candidate_cosign} is not compatible with Sigstore bundle v0.3" "O cosign em ${candidate_cosign} não é compatível com o pacote Sigstore v0.3."
        ;;
      *) log "Could not read the version of ${candidate_cosign}." "Não foi possível ler a versão de ${candidate_cosign}." ;;
    esac
  fi

  COSIGN_PATH="${TMP_DIR}/${COSIGN_NAME}"
  COSIGN_URL="${COSIGN_BASE_URL}/${COSIGN_NAME}"
  log "downloading pinned cosign verifier ${COSIGN_VERSION} (about 140 MB, single use)" "Download do verificador cosign ${COSIGN_VERSION} (cerca de 140 MB, uso único)"
  download "$COSIGN_URL" "$COSIGN_PATH" "$COSIGN_NAME"
  verify_file_sha256 "$COSIGN_PATH" "$COSIGN_SHA256" "cosign verifier"
  chmod 0755 "$COSIGN_PATH"
  [ -x "$COSIGN_PATH" ] || fail "Set TMPDIR to a folder where programs can run." "Defina TMPDIR com uma pasta que permita executar programas."
  COSIGN_BIN="$COSIGN_PATH"
}

need_arg() {
  if [ "$#" -lt 2 ] || [ "$2" = "" ]; then
    fail "$1 requires a value" "A opção $1 exige um valor."
  fi
}

installed_version() {
  if [ -x "$1" ] && [ "$SUDO_INSTALL" = "false" ]; then
    "$1" version </dev/null 2>/dev/null | awk '$1 == "compozy" { print $2; exit }'
  fi
}

shell_path() {
  if [ "${SHELL##*/}" = fish ]; then
    printf '%s' "$1" | sed "s/\\\\/\\\\\\\\/g;s/'/\\\\'/g"
  else
    printf '%s' "$1" | sed "s/'/'\\\\''/g"
  fi
}

show_path() {
  FIRST="$(command -v compozy || true)"
  if [ "$FIRST" = "$TARGET" ] || [ "$FIRST" -ef "$TARGET" ] 2>/dev/null; then
    NEXT=compozy
    return
  fi
  NEXT="'$(shell_path "$TARGET")'"
  case ":${PATH}:" in
    *":${INSTALL_DIR}:"*) [ -n "$FIRST" ] || return 0 ;;
    *) log "warning: ${INSTALL_DIR} is not on PATH" "Aviso: ${INSTALL_DIR} não está em PATH." ;;
  esac
  if [ -n "$FIRST" ]; then
    other="$(installed_version "$FIRST")"
    log "Your shell finds $FIRST $other first." "O shell encontra $FIRST $other primeiro."
  fi
  dir="$(shell_path "$INSTALL_DIR")"
  profile='~/.profile'
  case "${SHELL##*/}" in
    fish) log "fish_add_path '$dir'"; return ;;
    zsh) profile='~/.zshrc' ;;
    bash)
      profile='~/.bashrc'
      if [ "$OS" = darwin ]; then profile='~/.bash_profile'; fi
      ;;
  esac
  log "Run this command and add it to $profile." "Execute este comando e adicione-o a $profile."
  log "export PATH='$dir':\"\$PATH\""
}

# Compares only the numbers: a stable release replaces its own betas, and a local build has none.
is_newer_version() {
  awk -v installed="$1" -v requested="$2" 'BEGIN {
    sub(/^v/, "", installed)
    sub(/^v/, "", requested)
    release = "^[0-9]+[.][0-9]+[.][0-9]+"
    if (installed !~ release || requested !~ release) exit 1
    split(installed, a, /[.+-]/)
    split(requested, b, /[.+-]/)
    for (i = 1; i <= 3; i++) {
      if (a[i] + 0 > b[i] + 0) exit 0
      if (a[i] + 0 < b[i] + 0) exit 1
    }
    exit 1
  }'
}

main() {
  SHELL="${SHELL:-}"
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --version)
        need_arg "$1" "${2:-}"
        VERSION="$2"
        VERSION_EXPLICIT="true"
        shift 2
        ;;
      --version=*)
        VERSION="${1#*=}"
        [ "$VERSION" != "" ] || fail "--version requires a value" "A opção --version exige um valor."
        VERSION_EXPLICIT="true"
        shift
        ;;
      --dir)
        need_arg "$1" "${2:-}"
        INSTALL_DIR="$2"
        shift 2
        ;;
      --dir=*)
        INSTALL_DIR="${1#*=}"
        [ "$INSTALL_DIR" != "" ] || fail "--dir requires a value" "A opção --dir exige um valor."
        shift
        ;;
      --skip-bootstrap)
        SKIP_BOOTSTRAP="true"
        shift
        ;;
      --dry-run)
        DRY_RUN="true"
        shift
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        fail "unknown option: $1" "Opção desconhecida: $1"
        ;;
    esac
  done

  for required in awk sed find; do
    command -v "$required" >/dev/null 2>&1 || fail "$required is required" "É necessário instalar $required."
  done

  case "$VERSION" in
    [0-9]*) VERSION="v$VERSION" ;;
  esac
  if ! TAG="$VERSION" awk 'BEGIN {exit ENVIRON["TAG"] !~ /^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?$/}'; then
    fail "Use a release version such as v1.2.3 or 1.2.3." "Use uma versão como v1.2.3 ou 1.2.3."
  fi

  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*)
      fail "For Windows, visit https://compozy.com/download" "No Windows, acesse https://compozy.com/download"
      ;;
    Linux)
      OS="linux"
      ;;
    Darwin)
      OS="darwin"
      ;;
    *)
      fail "unsupported operating system: $(uname -s). CompozyOS installer supports macOS and Linux." "Sistema operacional incompatível: $(uname -s). O instalador do CompozyOS aceita macOS e Linux."
      ;;
  esac

  case "$(uname -m)" in
    x86_64|amd64)
      ARCH="x86_64"
      if [ "$OS" = darwin ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
        ARCH="arm64"
      fi
      ;;
    arm64|aarch64)
      ARCH="arm64"
      ;;
    *)
      fail "unsupported architecture: $(uname -m). CompozyOS installer supports x86_64 and arm64." "Arquitetura incompatível: $(uname -m). O instalador do CompozyOS aceita x86_64 e arm64."
      ;;
  esac

  case "${OS}/${ARCH}" in
    darwin/x86_64)
      COSIGN_NAME="cosign-darwin-amd64"
      COSIGN_SHA256="2347488e5d5b25336644024dfeca5601b190e91197a71a917bda44744aff106c"
      ;;
    darwin/arm64)
      COSIGN_NAME="cosign-darwin-arm64"
      COSIGN_SHA256="5cf948c2f4dfe59687bdd0b8523709067383e03982cc543475c8a7dc70e92a76"
      ;;
    linux/x86_64)
      COSIGN_NAME="cosign-linux-amd64"
      COSIGN_SHA256="4629c757b7618056f8ddd7e2625ae9fdd94c0372a65049520bc7d9df9efc7f71"
      ;;
    linux/arm64)
      COSIGN_NAME="cosign-linux-arm64"
      COSIGN_SHA256="c5d324e091826b0d7a78eb16fef316450b4eb9aaec045611c08ba06f5e73220a"
      ;;
    *)
      fail "unsupported cosign verifier platform: ${OS}/${ARCH}" "O verificador cosign não aceita a plataforma ${OS}/${ARCH}."
      ;;
  esac

  ARCHIVE_NAME="compozy_${OS}_${ARCH}.tar.gz"
  BASE_URL="https://github.com/${RELEASE_REPO}/releases/download/${VERSION}"
  ARCHIVE_URL="${BASE_URL}/${ARCHIVE_NAME}"
  CHECKSUM_URL="${BASE_URL}/checksums.txt"
  BUNDLE_URL="${BASE_URL}/checksums.txt.sigstore.json"

  SUDO_INSTALL=false
  if [ -n "${SUDO_USER:-}" ] && [ "$(id -u)" = 0 ]; then
    SUDO_INSTALL=true
    SKIP_BOOTSTRAP=true
  fi
  if [ "$INSTALL_DIR" = "" ]; then
    [ -n "${HOME:-}" ] || fail "HOME is unset. Specify --dir." "HOME não está definida. Informe --dir."
    if [ -d "/usr/local/bin" ] && [ -w "/usr/local/bin" ]; then
      INSTALL_DIR="/usr/local/bin"
    else
      [ "$SUDO_INSTALL" = false ] || fail "Run without sudo or specify a system folder with --dir." "Execute sem sudo ou use --dir com uma pasta do sistema."
      INSTALL_DIR="${HOME}/.local/bin"
    fi
  fi

  case "$INSTALL_DIR" in
    /*) ;;
    *) INSTALL_DIR="$(pwd)/$INSTALL_DIR" ;;
  esac
  while [ "$INSTALL_DIR" != "/" ] && [ "${INSTALL_DIR%/}" != "$INSTALL_DIR" ]; do
    INSTALL_DIR="${INSTALL_DIR%/}"
  done
  TARGET="${INSTALL_DIR}/compozy"
  if [ "$INSTALL_DIR" = "/" ]; then TARGET="/compozy"; fi
  if [ -L "$TARGET" ]; then
    fail "$TARGET is a symbolic link. Update it in the desktop app or use --dir with another folder." "$TARGET é um link simbólico. Atualize pelo app desktop ou use --dir com outra pasta."
  fi
  EXISTING_HOME=false
  if [ -n "${COMPOZY_HOME:-${HOME:-}}" ] && [ -f "${COMPOZY_HOME:-${HOME:-}/.compozy}/config.toml" ]; then
    EXISTING_HOME=true
    SKIP_BOOTSTRAP=true
  fi

  log "CompozyOS installer" "Instalador do CompozyOS"
  log "  release: ${RELEASE_REPO} ${VERSION}" "  versão: ${RELEASE_REPO} ${VERSION}"
  log "  platform: ${OS}/${ARCH}" "  plataforma: ${OS}/${ARCH}"
  log "  archive: ${ARCHIVE_URL}" "  arquivo: ${ARCHIVE_URL}"
  log "  target: ${TARGET}" "  destino: ${TARGET}"

  # An older compozy cannot open the database of a newer one, so only an explicit version goes back.
  if [ "$SUDO_INSTALL" = true ] && [ -x "$TARGET" ] && [ "$VERSION_EXPLICIT" = false ]; then
    fail "To replace $TARGET with sudo, specify --version $VERSION." "Para substituir $TARGET com sudo, especifique --version $VERSION."
  fi
  INSTALLED_VERSION="$(installed_version "$TARGET")"
  if [ -n "$INSTALLED_VERSION" ]; then
    log "  installed: $INSTALLED_VERSION" "  instalada: $INSTALLED_VERSION"
  fi
  if [ "$VERSION_EXPLICIT" = "false" ]; then
    if is_newer_version "$INSTALLED_VERSION" "$VERSION"; then
      fail "compozy ${INSTALLED_VERSION} at ${TARGET} is newer than ${VERSION}, the default of this installer. The installer changed nothing. To install ${VERSION} anyway, add --version ${VERSION}." "O compozy ${INSTALLED_VERSION} em ${TARGET} é mais recente que ${VERSION}, o padrão deste instalador. O instalador não alterou nada. Para instalar ${VERSION} mesmo assim, adicione --version ${VERSION}."
    fi
  fi

  if [ "$DRY_RUN" = "true" ]; then
    log "  bootstrap: $([ "$SKIP_BOOTSTRAP" = "true" ] && printf 'skipped' || printf 'interactive when /dev/tty is available')" "  configuração inicial: $([ "$SKIP_BOOTSTRAP" = "true" ] && printf 'ignorada' || printf 'interativa quando /dev/tty estiver disponível')"
    show_path
    log "dry run complete" "Simulação concluída."
    exit 0
  fi

  command -v curl >/dev/null 2>&1 || fail "curl is required" "É necessário instalar o curl."
  command -v tar >/dev/null 2>&1 || fail "tar is required" "É necessário instalar o tar."

  if command -v sha256sum >/dev/null 2>&1; then
    CHECKSUM_CMD="sha256sum"
  elif command -v shasum >/dev/null 2>&1; then
    CHECKSUM_CMD="shasum"
  else
    fail "sha256sum or shasum is required to verify the download" "Instale sha256sum ou shasum para verificar o download."
  fi

  TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/compozy-install.XXXXXX")" ||
    fail "Set TMPDIR to a writable folder." "Defina TMPDIR com uma pasta que aceite gravações."
  TMP_TARGET=""

  cleanup() {
    rm -rf "$TMP_DIR"
    if [ "$TMP_TARGET" != "" ] && [ -f "$TMP_TARGET" ]; then
      rm -f "$TMP_TARGET"
    fi
  }

  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  resolve_cosign

  ARCHIVE_PATH="${TMP_DIR}/${ARCHIVE_NAME}"
  CHECKSUM_PATH="${TMP_DIR}/checksums.txt"
  BUNDLE_PATH="${TMP_DIR}/checksums.txt.sigstore.json"
  EXTRACT_DIR="${TMP_DIR}/extract"

  log "downloading archive" "Download do arquivo"
  download "$ARCHIVE_URL" "$ARCHIVE_PATH" "$ARCHIVE_NAME"
  download "$CHECKSUM_URL" "$CHECKSUM_PATH" "checksums.txt"
  download "$BUNDLE_URL" "$BUNDLE_PATH" "checksums.txt.sigstore.json"

  log "verifying checksum provenance" "Verificação da origem da soma de verificação"
  TUF_ROOT="$TMP_DIR/tuf" "$COSIGN_BIN" verify-blob "$CHECKSUM_PATH" \
    --bundle "$BUNDLE_PATH" \
    --certificate-identity-regexp "$COSIGN_CERT_IDENTITY_REGEXP" \
    --certificate-oidc-issuer "$COSIGN_CERT_OIDC_ISSUER" >/dev/null

  CHECKSUM_LINE="$(awk -v file="$ARCHIVE_NAME" '$2 == file { print; found=1; exit } END { if (!found) exit 1 }' "$CHECKSUM_PATH" || true)"
  [ "$CHECKSUM_LINE" != "" ] || fail "checksums.txt does not include ${ARCHIVE_NAME}" "O arquivo checksums.txt não contém ${ARCHIVE_NAME}."

  log "verifying checksum" "Verificação da integridade do arquivo"
  if [ "$CHECKSUM_CMD" = "sha256sum" ]; then
    printf '%s\n' "$CHECKSUM_LINE" | (cd "$TMP_DIR" && sha256sum -c - >/dev/null)
  else
    printf '%s\n' "$CHECKSUM_LINE" | (cd "$TMP_DIR" && shasum -a 256 -c - >/dev/null)
  fi

  mkdir -p "$EXTRACT_DIR"
  tar -xzf "$ARCHIVE_PATH" -C "$EXTRACT_DIR"

  BIN_PATH="$(find "$EXTRACT_DIR" -type f -name compozy | head -n 1)"
  [ "$BIN_PATH" != "" ] || fail "archive did not contain a compozy binary" "O arquivo não contém o binário compozy."

  mkdir -p "$INSTALL_DIR"
  TMP_TARGET="$(mktemp "${INSTALL_DIR}/.compozy.tmp.XXXXXX")"
  cp "$BIN_PATH" "$TMP_TARGET"
  chmod 0755 "$TMP_TARGET"
  mv "$TMP_TARGET" "$TARGET"
  TMP_TARGET=""

  log "installed ${TARGET}" "Instalação concluída em ${TARGET}."
  "$TARGET" version >/dev/null
  log "verified compozy version" "Versão do compozy verificada."

  wizard_status=0
  if [ "$SKIP_BOOTSTRAP" = "true" ]; then
    log "bootstrap skipped" "Configuração inicial ignorada."
  elif (: </dev/tty >/dev/tty) 2>/dev/null; then
    log "starting compozy install" "Início de compozy install"
    "$TARGET" install </dev/tty >/dev/tty || wizard_status=$?
  else
    log "no interactive terminal detected" "Nenhum terminal interativo disponível."
    SKIP_BOOTSTRAP=true
  fi

  show_path
  if [ "$SUDO_INSTALL" = true ]; then
    log "Run $NEXT install as $SUDO_USER without sudo." "Execute $NEXT install como $SUDO_USER sem sudo."
  elif [ "$EXISTING_HOME" = true ]; then
    log "Your configuration is unchanged. To edit it, run $NEXT install." "O instalador preservou a configuração. Para editá-la, execute $NEXT install."
  elif [ "$SKIP_BOOTSTRAP" = true ] || [ "$wizard_status" != 0 ]; then
    log "next: $NEXT install" "Próximo comando: $NEXT install"
  fi
  if [ "$EXISTING_HOME" = true ] || [ -n "$INSTALLED_VERSION" ]; then
    log "To use the new version, run $NEXT daemon restart." "Para usar a nova versão, execute $NEXT daemon restart."
  fi
  return "$wizard_status"
}

main "$@"
}
