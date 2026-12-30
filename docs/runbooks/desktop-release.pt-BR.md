# Operações de lançamento para desktop

As versões estáveis para desktop leem manifestos da branch `channel-stable`. As versões da série beta v0.3 leem `channel-beta`. `channel-beta` permanece na versão beta de transição (`0.3.0-beta.39`). O aplicativo dessa versão lê `channel-stable`. Assim, todas as versões beta anteriores podem chegar à versão estável. As versões estáveis publicam somente em `channel-stable`. Os pacotes de cada versão são artefatos imutáveis da release no GitHub. Ao publicar ou corrigir um canal, a operação cria um commit de auditoria e atualiza a branch com compare-and-swap (CAS). A atualização só ocorre se a branch ainda estiver na revisão consultada.

O workflow de release faz as publicações de rotina. Use os comandos a seguir para ensaiar a publicação ou corrigir um canal publicado.

## Dados obrigatórios

Defina `GITHUB_TOKEN` com um token que permita ler a release, criar objetos Git e atualizar a branch do canal. Defina `GITHUB_REPOSITORY` como `owner/name`.

O workspace de publicação contém os seguintes diretórios.

- Um diretório de referência com os artefatos exatos da versão para desktop, `compat.json` e `checksums.txt`.
- Um diretório de canal com `latest-mac.yml`, `latest-linux.yml` e `generation.json`. Adicione `latest.yml` se a versão incluir o Windows.

O diretório de referência deve conter estes arquivos com os nomes e versões indicados.

- `CompozyOS-<version>-mac-arm64.dmg`
- `CompozyOS-<version>-mac-arm64.zip`
- `CompozyOS-<version>-mac-x64.dmg`
- `CompozyOS-<version>-mac-x64.zip`
- `CompozyOS-<version>-linux-x64.AppImage`
- `CompozyOS-<version>-linux-x64.deb`
- `CompozyOS-<version>-linux-x64.pacman`

Se a versão incluir o Windows, adicione os arquivos a seguir.

- `CompozyOS-<version>-win-x64.exe`
- `CompozyOS-<version>-win-x64.exe.blockmap`

## Assinatura e validação no Windows

`WINDOWS_DESKTOP_RELEASE` controla os pacotes de desktop para Windows no workflow Release. Se a variável estiver ausente ou tiver o valor `false`, o workflow omite o build, a assinatura, o teste básico e o feed do aplicativo para Windows. A geração dos artefatos da CLI e os testes do instalador para Windows no CI continuam ativos.

Depois que a Microsoft aprovar a identidade do Azure Artifact Signing, ative o Windows para a próxima versão.

1. Crie o Certificate Profile na conta aprovada do Azure Artifact Signing.
2. Defina `AZURE_CERTIFICATE_PROFILE` com o nome exato do Certificate Profile.
3. Inicie o workflow Release com `windows_signing_check=true` e a referência, a versão e o canal desejados.
4. Confirme que `Verify Windows Authenticode signatures` passou para o instalador, o aplicativo e o runtime incluído.
5. Defina a variável `WINDOWS_DESKTOP_RELEASE` do repositório no GitHub Actions como `true`.

A verificação de assinatura gera somente o build para Windows. Ela não cria uma release ou tag nem envia artefatos de desktop.

Mantenha o mesmo valor durante a validação, a publicação e as novas tentativas da mesma versão. Para omitir o Windows em outra versão, remova a variável ou defina-a como `false` antes da validação.

O build das versões para Windows usa `windows-latest` e as versões do Electron e do `electron-builder` fixadas no repositório. A assinatura de produção usa a integração nativa com o Azure Trusted Signing e os segredos da organização `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET`, `AZURE_CODE_SIGNING_ACCOUNT` e `AZURE_CERTIFICATE_PROFILE`. Conceda ao repositório acesso a esses segredos. Você não precisa criar um certificado PFX nem uma senha.

Defina a variável `AZURE_SIGNING_ENDPOINT` do repositório com o endpoint HTTPS regional da conta. Defina `AZURE_PUBLISHER_NAME` com o Common Name (CN) exato do certificado. Esses metadados públicos identificam o signatário. O pacote inclui o nome do editor em `app-update.yml` para o Electron verificar os próximos instaladores. As credenciais de autenticação permanecem no ambiente do runner. O job de release falha se faltar uma configuração ou se a assinatura Authenticode do instalador, do executável do Electron ou do `compozy.exe` incluído for inválida. Nunca use o certificado temporário do CI em uma versão pública.

Após assinar o runtime, o hook de empacotamento gera novamente o manifesto SHA-256 incluído no pacote. O canal publica `latest.yml`. O instalador exato e seu blockmap passam a integrar o catálogo de checksums e os artefatos imutáveis da release. A leitura de commits antigos do canal aceita a ausência do manifesto do Windows. As publicações com suporte ao Windows exigem esse manifesto.

O CI de PRs instala pacotes NSIS de teste da versão de referência e da próxima versão, assinados com um certificado temporário confiável. Depois, testa a inicialização real do Electron, o controle da CLI por named pipe, a atualização nativa e a preservação dos dados. Os testes básicos da release e da simulação instalam o artefato transferido em um runner Windows novo.

Para gerar um build local no Windows, instale as versões do Go, Bun e Git indicadas no repositório. Em seguida, execute o comando abaixo.

```powershell
bun install --frozen-lockfile
bunx turbo run build --filter=compozy-web
bun run --cwd desktop build
```

Os pacotes locais só recebem assinatura se você fornecer as credenciais. O job de produção exige assinatura e impede a publicação de pacotes para Windows sem assinatura.

## Touch ID e o perfil de provisionamento

O aplicativo para macOS guarda em um grupo das Chaves do macOS a chave que aprova pedidos de senha. O macOS só permite usar esse grupo se um perfil de provisionamento Developer ID o autorizar. A release inclui a permissão e o perfil juntos, ou nenhum dos dois:

- Sem o secret `APPLE_PROVISIONING_PROFILE`, a release continua. O aplicativo não recebe a permissão, e a página de configuração orienta a pessoa a aprovar em um navegador ou no celular.
- Com o secret, `Generate release builder configuration` confere a equipe, o aplicativo, o grupo, o tipo do perfil e a data de validade. Um perfil incorreto interrompe o build antes da assinatura.

Crie o perfil na equipe Compozy, LLC, depois que a release passar a usar a assinatura dela. Uma release assinada pela equipe Gennera sai sem perfil.

Uma pessoa com a função Account Holder ou Admin na equipe do Apple Developer cria o perfil uma única vez:

1. Abra [Certificates, Identifiers & Profiles](https://developer.apple.com/account/resources) e selecione **Identifiers**.
2. Encontre o App ID explícito `com.compozy.os`. Se ele não existir, selecione **+**, **App IDs**, **App** e **Explicit** para registrá-lo. Não crie outro bundle ID.
3. Mantenha as capabilities como estão. O grupo das Chaves não exige uma capability no portal, porque cada perfil autoriza os grupos que começam com o ID da equipe.
4. Selecione **Profiles** e depois **+**. Em **Distribution**, selecione **Developer ID** e depois **Continue**. Não selecione um perfil de desenvolvimento nem da Mac App Store.
5. Selecione o App ID `com.compozy.os`.
6. Selecione o certificado **Developer ID Application** contido em `APPLE_CERTIFICATE`. Se a lista mostrar mais de um, compare as datas de validade. Um perfil com outro certificado impede a abertura do aplicativo.
7. Dê ao perfil o nome `CompozyOS Developer ID`, selecione **Generate** e baixe o arquivo.
8. Codifique o arquivo e salve-o como o secret `APPLE_PROVISIONING_PROFILE` do GitHub Actions, no mesmo local de `APPLE_CERTIFICATE`:

   ```bash
   base64 -i CompozyOS_Developer_ID.provisionprofile | gh secret set APPLE_PROVISIONING_PROFILE --repo compozy/compozy
   ```

9. Execute a [verificação de assinatura no macOS](#verificação-de-assinatura-no-macos). Abra o aplicativo baixado em um Mac, acesse **Cofre → 1Password** e configure o dispositivo.

O macOS confere o perfil sempre que o aplicativo abre. Com o perfil vencido, o aplicativo não abre, mesmo que já esteja instalado. A Apple define validade de 18 anos para um perfil Developer ID. Registre a data. Crie outro perfil quando substituir o certificado.

Depois de uma release com o perfil, não remova o secret. A versão seguinte não conseguiria usar as chaves guardadas pelo aplicativo, e cada Mac precisaria de outra forma de aprovação.

Referências: [Developer ID](https://developer.apple.com/support/developer-id/), [perfis de provisionamento (TN3125)](https://developer.apple.com/documentation/technotes/tn3125-inside-code-signing-provisioning-profiles) e [`app.configureWebAuthn` do Electron](https://www.electronjs.org/docs/latest/api/app#appconfigurewebauthnoptions-macos).

## Verificação de assinatura no macOS

Use esta verificação para testar um aplicativo assinado para macOS antes de uma release. O acesso às Chaves do macOS, por exemplo, depende da assinatura.

1. Inicie o workflow Release com `macos_signing_check=true` e a referência, a versão e o canal desejados. Deixe `windows_signing_check` desativado. Com as duas verificações ativas, não resta nenhum aplicativo para gerar.
2. Confirme que `Verify macOS provenance and updater archive` e `Verify the macOS bridge in the updater ZIP` passaram.
3. Baixe o artefato `macos-signing-check-<version>` da execução. O GitHub o mantém por sete dias.
4. Confirme que `Open the signed macOS app` passou. A etapa abre o aplicativo assinado e espera o runtime iniciar.

A verificação gera, assina e notariza somente o aplicativo para macOS arm64. Ela não cria uma release ou tag nem envia artefatos de release. Uma segunda execução com a mesma versão, iniciada na mesma branch, cancela a primeira.

O artefato contém o arquivo do aplicativo e `web-dist.zip`. O aplicativo inclui os recursos web fixados no repositório, que podem ser mais antigos que a referência da release. Para testar a interface web dessa referência, extraia `web-dist.zip` e defina `COMPOZY_WEB_DIST_DIR` com a pasta `dist` antes de iniciar o daemon.

## Migração do app para Mac para a Compozy, LLC

Assine e publique a ponte antes de **1º de fevereiro de 2027 às 19h12 em São Paulo** (22h12 UTC).
O certificado da Gennera vence nesse horário. Não temos acesso para renová-lo. Mantenha a ponte com timestamp disponível após o vencimento.
A Apple verifica o [perfil Developer ID](https://developer.apple.com/help/account/certificates/create-developer-id-certificates/) incorporado a cada abertura do app.

### Release 1 — Ponte da Gennera

1. Mantenha os secrets da Gennera e o bundle ID `com.compozy.os`. Deixe o provisioning profile opcional sem valor.
2. Execute a verificação de assinatura do macOS para a versão estável com `desktop_feed=stable`.
3. Confirme que o app atende ao próprio designated requirement (DR) e mantém a assinatura da equipe `B652LX5VLB`.
4. Publique com `release_channel=stable` e `desktop_feed=stable`. Registre a versão, a tag e o commit do canal.
5. Confirme que o GitHub Latest aponta para a ponte. Compare os dois manifestos do Mac em `channel-stable`.
6. Teste a atualização pelo app estável anterior em Intel e Apple silicon. Inclua um Mac sem acesso a `raw.githubusercontent.com`.
7. Suspenda novas releases até concluir as mudanças da segunda etapa.

A publicação estável grava os mesmos ZIPs verificados em `desktop/latest-mac.yml` e `desktop/mac/latest-mac.yml` no mesmo commit.
A ponte assinada lê o segundo caminho. Linux e Windows mantêm os caminhos atuais.

O daemon antigo consulta o GitHub Latest. O app pode baixar a release registrada mesmo quando o feed indica outra versão.
A beta `0.3.0-beta.39` escolhe a maior versão estável entre as primeiras 100 releases.
Congelar apenas o manifesto antigo deixa esses dois caminhos abertos.
A partir da ponte, os binários estáveis oficiais leem `desktop/generation.json` pela API do GitHub e consultam a tag exata.
Isso vale para todas as plataformas porque o GitHub Latest é global. O catálogo assinado continua protegendo cada download.

A CLI e o daemon independentes seguem a versão promovida, mesmo quando o arquivo de estado permanece após a remoção do app.
Depois que o canal promove a ponte, o app antigo no Mac recebe primeiro a ponte. O daemon incluído no app segue a versão do app.
Antes dessa promoção, os dois componentes ficam na versão promovida.
Em uma atualização conjunta, cada componente usa a tag, o artefato e o digest do seu catálogo assinado.
Se o runtime promovido exige um app mais novo que o instalado, a atualização conjunta instala só o app. A próxima verificação oferece o runtime.
Depois da instalação da ponte, os dois componentes seguem a versão promovida.

### Release 2 — Compozy, LLC

Estas mudanças pertencem à próxima release. Não use o publicador da ponte com a nova assinatura.

1. Fixe `internal/update.appleTeamBridge` na versão da ponte sem `v` nos dois comandos de build.
   Substitua os valores dinâmicos em `.goreleaser.yml` e `desktop/scripts/build-runtime.ts`.
2. Altere a publicação, a verificação e o reparo do canal estável para usar `desktop/mac/latest-mac.yml` no Mac.
   Mantenha `desktop/latest-mac.yml` na ponte e `channel-beta` congelado. Preserve os artefatos e o catálogo assinado da ponte.
3. Obtenha autorização para mudar o rótulo público no GitHub. Mantenha o GitHub Latest na ponte.
   Defina `github_make_latest=false` e `github_prerelease=true` antes de cada publicação com a nova equipe, inclusive nas repetições.
   [O GitHub exclui prereleases do Latest](https://docs.github.com/en/rest/releases/releases#get-the-latest-release).
   A beta antiga também ignora tags estáveis com esse rótulo. Mantenha SemVer estável, npm, Homebrew e o canal estável.
   Confira os downloads do site e as automações que filtram prereleases. Use a tag da geração ativa nesses links.
4. Substitua o hook e a verificação da ponte pelo DR padrão exclusivo da Compozy e pela verificação da nova equipe.
   Preserve as duas identidades do daemon, o bundle ID, o hardened runtime e a criptografia de cookies.
5. Como Account Holder, crie um certificado Developer ID Application para a Compozy, LLC com uma nova solicitação de assinatura.
   [Substitua os cinco secrets](desktop-release-credentials.md#change-the-apple-team) de assinatura e notarização juntos. Execute a verificação de assinatura com a equipe `2TRP2P2Q2A`.
6. Teste o ZIP novo contra o DR da ponte nas duas arquiteturas. Confirme que o DR anterior rejeita o ZIP.
7. Publique após o ensaio real. Confirme a sequência do app antigo para a ponte e da ponte para a Compozy.
   Repita com a CLI independente e a beta de transição. Se a lista omitir a ponte, instale o DMG verificado dela.

### Recuperação e avisos do macOS

1. Suspenda a publicação em caso de falha. Preserve a última ponte funcional no feed antigo e no GitHub Latest.
2. Antes da troca, restaure todas as credenciais anteriores somente enquanto forem válidas.
3. Após a troca, [repare o canal ativo](#como-corrigir-o-canal) com a geração verificada da ponte.
   Use o publicador que preserva o feed antigo. O reparo não rebaixa versões instaladas.
4. Publique uma versão superior corrigida com a equipe Compozy para quem já atualizou. Evite revogar o certificado antigo durante a rotação.

O macOS pode pedir novamente acesso ao microfone, à câmera, à automação ou às Chaves. Confira o app antes de permitir.
Talvez seja necessário entrar na conta ou cadastrar o Touch ID novamente. Preserve as Chaves, os dados do navegador e o workspace.
O DR não transfere grupos de acesso entre equipes. Consulte as [referências da assinatura](desktop-release.md#signing-evidence).

## Como publicar uma geração

```bash
go run ./cmd/compozy-desktop-release publish \
  --operation-id "desktop-release-<version>-publish" \
  --channel stable \
  --version "<version>" \
  --repository "$GITHUB_REPOSITORY" \
  --asset-dir .artifacts/authority \
  --channel-dir .artifacts/channel \
  -o json
```

Passe `--without-windows` se a versão não incluir pacotes de desktop para Windows. A publicação verifica o inventário local exato e o catálogo de checksums. Depois, envia ou verifica cada artefato imutável da release. A operação cria um commit com os manifestos aplicáveis e `generation.json`, depois atualiza `channel-<channel>`. O resultado em JSON inclui `operation`, `channel_ref_before`, `channel_ref_after`, `verified_inventory`, `audit_commit` e `outcome`.

Reutilize o ID da operação ao repetir uma publicação interrompida. Com o mesmo ID, a operação retorna `already_completed` e evita outra mudança de canal.

O arquivo `compat.json` da release contém `min_app_version`, que identifica a versão mais antiga do aplicativo disponível nos canais atendidos. Uma versão estável também atende `channel-beta`, que permanece congelado. O aplicativo de transição instalado por esse canal lê `channel-stable`.

```bash
go run ./cmd/compozy-desktop-release compatibility-channels --channel stable
# {"channels":["stable","beta"]}
go run ./cmd/compozy-desktop-release min-app-version --version <version> \
  --live <channel-stable version, empty when unpublished> --live <channel-beta version>
```

## Como migrar da versão beta para a estável

O atualizador de uma versão beta instalada aceita apenas versões beta mais novas da mesma série. O aplicativo lê `channel-beta`. A versão de transição leva essas instalações para `channel-stable` em uma única etapa.

1. Faça o merge das ferramentas da versão estável em `main` enquanto `RELEASE_AUTO_CHANNEL` ainda tiver o valor `beta`.
2. Execute o workflow de release com `release_version=0.3.0-beta.39`, `release_channel=beta` e `desktop_feed=stable`. Ele publica uma versão preliminar beta e a geração `channel-beta` correspondente. O aplicativo dessa versão lê `channel-stable`.
3. Defina `RELEASE_AUTO_CHANNEL=stable` e faça o merge da PR da versão estável. A geração fica em `channel-stable`.

As versões beta anteriores passam para a versão de transição. Essa versão recebe a atualização estável. Nunca mais publique em `channel-beta`. Uma nova geração nesse canal impediria a migração das instalações que ainda não chegaram à versão de transição.

## Como selecionar uma geração que já funcionou

Só use um commit do canal com a linha de auditoria exata `known_good=true`. Consulte o histórico em ordem e o registro da geração.

```bash
git fetch origin channel-stable
git log --format=fuller origin/channel-stable -- desktop/generation.json
git show <commit>:desktop/generation.json
```

Confirme os valores solicitados de `version`, `operation_id`, `published_at` e `min_app_version`. Verifique também se a release da versão no GitHub ainda contém todos os pacotes e `compat.json`. O processo de reparo recusa uma geração com artefatos ausentes ou vazios.

## Como corrigir o canal

```bash
go run ./cmd/compozy-desktop-release repair \
  --operation-id "desktop-release-<version>-repair-<incident-id>" \
  --channel stable \
  --version "<known-good-version>" \
  --repository "$GITHUB_REPOSITORY" \
  -o json
```

O reparo copia os manifestos de uma geração verificada para um novo commit de auditoria. Em seguida, atualiza o canal para esse commit com CAS. Corrija cada canal afetado separadamente. O commit anterior e a release da versão permanecem intactos.

## Como se recuperar de `channel_cas_conflict`

`channel_cas_conflict` indica que outro processo de publicação atualizou a branch depois da leitura feita por esta operação. Não force o push nem repita a operação imediatamente com outro ID.

1. Busque a branch `channel-<channel>` em conflito e consulte o último `desktop/generation.json`.
2. Se o registro já contiver o ID da operação, repita o mesmo comando e aceite `already_completed`.
3. Se outra operação válida tiver concluído a atualização, decida se essa geração deve continuar ativa.
4. Publique a geração mais recente desejada ou execute `repair` com uma versão já verificada. Use um novo ID exclusivo para o incidente.

As outras falhas determinísticas são `inventory_incomplete`, quando um artefato obrigatório falta ou está vazio, e `verification_failed`, quando há versões, manifestos, checksums, compatibilidade ou respostas do GitHub inválidos.

## Como inspecionar o canal ativo

```bash
git fetch origin channel-stable channel-beta
git rev-parse origin/channel-stable origin/channel-beta
git show origin/channel-stable:desktop/generation.json
git show origin/channel-stable:desktop/latest-mac.yml
git show origin/channel-stable:desktop/mac/latest-mac.yml
git show origin/channel-stable:desktop/latest-linux.yml
# If the release includes Windows:
git show origin/channel-stable:desktop/latest.yml
```

O SHA da branch deve coincidir com `channel_ref_after` e `audit_commit` do comando. Os manifestos ativos devem indicar uma única versão e apontar apenas para artefatos imutáveis de `https://github.com/<owner>/<repo>/releases/download/v<version>/...`.

A migração para o Electron já removeu o bucket de distribuição antigo e o registro DNS. As operações de rotina não usam esses recursos. Não os recrie como alternativa. As instalações desatualizadas continuam com falhas de verificação até o operador baixar a versão atual no GitHub.
