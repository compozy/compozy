# Operações do Compozy Cloud

O Compozy Cloud coordena as contas e o acesso aos computadores. As sessões dos agentes são executadas nos computadores que as hospedam. Os prompts, arquivos e o tráfego das sessões permanecem nesses computadores e nas rotas entre eles.

O código-fonte do Compozy Cloud (`cmd/compozy-cloud/`, `internal/cloud/` e `infra/cloud-edge/`) está disponível sob a Functional Source License 1.1 com licença futura MIT (`FSL-1.1-MIT`). Consulte a [licença do código-fonte do Cloud](https://github.com/compozy/compozy/blob/main/internal/cloud/LICENSE).

## Endpoints públicos

| Endpoint                                      | Resposta                                                                                                   |
| --------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| `GET /healthz`                                | `200` com `{"status":"ok"}` quando a réplica pode atender a solicitações                                   |
| `GET /v1/jwks` e `GET /.well-known/jwks.json` | O mesmo conjunto de chaves públicas Ed25519, inclusive as chaves de verificação mantidas durante a rotação |
| `GET /v1/gate-policy`                         | Um JWS compacto (`application/jose`) com `mode`, `until`, `message` e `iat`                                |

A lista opcional `retired` identifica os IDs das chaves de assinatura revogadas. O Cloud omite essas chaves de `keys` e envia a revogação aos computadores conectados. Eles encerram as sessões remotas emitidas com uma chave de assinatura revogada.

A política determina se o login é obrigatório ou se há um período de tolerância temporário. Durante a tolerância, `until` indica uma data em UTC no formato RFC 3339. Quando o login é obrigatório, o valor é `null`. O campo `iat` registra o horário Unix em segundos. Antes de aplicar a tolerância, verifique a assinatura com o JWKS do Cloud e confirme que o prazo ainda não venceu.

Uma réplica indisponível ou que está encerrando as conexões pode retornar `503 cloud_unavailable`. Solicitações de login e gravações no escopo da conta podem retornar `429 rate_limited`. Ambas as respostas incluem `Retry-After` em segundos.

## Login do dispositivo

| Endpoint                               | Finalidade                                                                                                             |
| -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `POST /v1/device-flow`                 | Iniciar o login com ID de instalação, nome e plataforma. Opcionalmente, definir `provider` como `google` ou `github`.  |
| `GET /activate`                        | Digitar ou confirmar o código exibido pelo CompozyOS e continuar com a Apple, o Google ou o GitHub.                    |
| `POST /v1/device-flow/token`           | Consultar o estado com o código do dispositivo e trocar a autorização concedida por um token de registro de uso único. |
| `DELETE /v1/device-flow/{device_code}` | Cancelar uma solicitação pendente ou já autorizada.                                                                    |
| `POST /v1/devices/enroll`              | Trocar o token de registro e uma prova da chave P-256 solicitada por uma sessão do dispositivo.                        |
| `POST /v1/session/refresh`             | Trocar a credencial de renovação do dispositivo e receber um novo token de acesso.                                     |
| `POST /v1/session/logout`              | Revogar a sessão do dispositivo. Um login posterior pode reutilizar o mesmo dispositivo e a mesma chave.               |

Antes de continuar, confira o código exibido, o nome do computador e a localização da solicitação. O código exibido expira em 15 minutos. Aguarde cinco segundos antes da primeira consulta. Acrescente cinco segundos ao intervalo quando o serviço retornar `slow_down`. Tokens de registro expiram em cinco minutos.

As duas réplicas do Cloud compartilham as cotas de login por IP do cliente. Você pode iniciar dez fluxos de dispositivo por hora. A ativação e os callbacks OAuth compartilham uma cota de 30 solicitações a cada dez minutos. A autorização do navegador e o login de cobrança permitem, cada um, 30 solicitações a cada dez minutos.

Se a solicitação preferir HTML, o login exibe uma página de recuperação com `data-error-code="rate_limited"`. A resposta inclui `Retry-After`. O fluxo de dispositivo e as solicitações programáticas recebem o erro em JSON.

Envie as credenciais de registro e renovação no cabeçalho `Authorization` e a prova no cabeçalho `DPoP`. Um token de acesso vale por 15 minutos. Nas chamadas com token de acesso, a prova inclui o hash do token em `ath`. Mantenha em sigilo o código do dispositivo, o token de registro e as credenciais de sessão.

A cada renovação, armazene um novo `rotation_id` antes de enviar a solicitação. Codifique 32 bytes aleatórios em base64url sem preenchimento. Envie o valor no corpo JSON.

Se a resposta se perder, repita a solicitação com o mesmo ID e a mesma credencial. Use uma nova prova da mesma chave de dispositivo. Após a suspensão do computador, o Cloud pode retornar a mesma credencial substituta se ela ainda for a atual e o dispositivo e a sessão estiverem ativos. Uma alteração em outro dispositivo preserva essa possibilidade de recuperação. Usar outro ID de operação com a credencial antiga revoga a sessão.

Solicitações sem ID mantêm a janela de dois minutos para novas tentativas e exigem a mesma época de segurança da conta.

O Cloud vincula os logins do Google e do GitHub quando os e-mails verificados coincidem. Se a conta ficar sem administradores ativos, escolha **Recuperar acesso de administrador** na página de ativação do Google e autentique-se novamente. Abra o link de ativação em uma janela privada se o Google reutilizar um login anterior.

### Implante a recuperação de renovações

1. Aplique a migração 14 do Cloud antes de implantar o servidor.
2. Atualize todas as réplicas que processam renovações. Retire as réplicas antigas do grupo que atende a essas solicitações.
3. Com uma conta de teste, confirme que outra réplica retorna a mesma credencial em uma nova tentativa após dois minutos.
4. Só então publique clientes que enviam `rotation_id`.

Um servidor antigo pode revogar uma sessão válida ao receber uma tentativa atrasada. Preserve o esquema e os segredos de assinatura. Para reverter a implantação, use uma versão compatível com a recuperação de rotações ou implante uma correção em uma versão posterior. Uma sessão revogada exige novo login.

## Login pelo navegador em uma rota hospedada

Uma rota hospedada inicia o login do navegador em `GET /v1/browser/authorize` com o nome de host, a `public_jwk` do navegador, o estado OAuth e o desafio PKCE. O Compozy Cloud pode reutilizar uma sessão web própria por até 30 dias de inatividade, com limite de 90 dias desde o login. O cookie próprio `__Host-compozy_bd` associa as chaves separadas de cada origem do navegador a um único dispositivo da conta.

O computador de destino verifica a prova `DPoP` do navegador e chama `POST /v1/browser/token` com a própria chave. A solicitação informa `code`, `code_verifier` e o `jkt` da chave da prova. O código expira após 60 segundos. A troca com a chave correspondente ativa a chave, avança a época de segurança da conta e retorna uma autorização de navegador vinculada à chave. Uma chave diferente retorna `browser_key_mismatch`. Se a autorização redirecionar com `browser_key_rebind_required`, o navegador precisa de uma nova chave. A chave original permanece com o dispositivo original.

## Login pelo celular

O [app CompozyOS para celular](https://compozy.com/pt-BR/docs/computers/phone-app) entra com PKCE no navegador de autenticação
do sistema. Ele nunca vê um cookie do navegador. Cada login cria um dispositivo novo do tipo
`mobile`, ligado a uma chave de hardware nova. Um dispositivo `mobile` nunca é administrador e não
conta para a regra do primeiro administrador.

| Endpoint                            | Finalidade                                                                                                                                                     |
| ----------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /v1/mobile/authorize`          | Iniciar o login com `provider` (`apple`, `google` ou `github`), `purpose` (`enroll` ou `reauth`), `redirect_uri` e um `code_challenge` S256.                   |
| `POST /v1/mobile/token`             | Resgatar uma vez um código `enroll` com `code_verifier`, `public_jwk`, `name`, `platform` e `model`. Retorna a sessão do dispositivo e a conta.                |
| `POST /v1/mobile/sign-in/apple`     | Cadastrar com um token de identidade nativo do Sign in with Apple no iOS. Com `X-Compozy-Purpose: reauth` e uma credencial de dispositivo, autenticar de novo. |
| `POST /v1/auth/callback/apple`      | Receber o callback `form_post` da Apple para login na web, no desktop e no Android.                                                                            |
| `POST /v1/mobile/reauth`            | Resgatar um código `reauth` para a conta do dispositivo que chama. Nenhum dispositivo é cadastrado.                                                            |
| `POST /v1/mobile/reauth/email-code` | Confirmar o código de 6 dígitos que uma nova autenticação do GitHub envia ao e-mail da conta.                                                                  |

O URI de redirecionamento precisa estar em `COMPOZY_CLOUD_MOBILE_REDIRECT_URIS`, uma lista separada por
vírgulas. Um código expira em
2 minutos e só pode ser resgatado uma vez. Um código reutilizado ou expirado, uma finalidade errada ou
um verificador diferente retorna `400 invalid_grant`. Um token inválido da Apple retorna
`401 apple_token_invalid`.

Excluir a conta pelo celular exige uma nova autenticação nos últimos 10 minutos. O Google e a Apple
provam um login recente com o `auth_time` do token de ID (a Apple usa `iat` quando falta `auth_time`)
de até 60 segundos. A nova autenticação do GitHub retorna `202` com `{"next":"email_code"}` e envia um
código válido por 10 minutos, com 5 tentativas. Uma nova autenticação que não é recente retorna
`403 fresh_auth_required`. Uma nova autenticação de outra conta retorna
`403 reauth_account_mismatch`.

O login com a Apple exige `COMPOZY_CLOUD_APPLE_TEAM_ID`, `COMPOZY_CLOUD_APPLE_KEY_ID` e
`COMPOZY_CLOUD_APPLE_PRIVATE_KEY`. Defina `COMPOZY_CLOUD_APPLE_SERVICES_ID` para o fluxo da web, do
desktop e do Android. Defina `COMPOZY_CLOUD_APPLE_BUNDLE_ID` para o login nativo no iOS. Sem nenhuma
chave da Apple, as páginas de login não mostram a opção de continuar com a Apple.

### Operações do celular

Uma sessão de dispositivo `mobile` só acessa estas rotas de dispositivo: `POST /v1/session/refresh`,
`POST /v1/session/logout`, `GET /v1/account`, `DELETE /v1/account`, `GET /v1/devices`,
`GET /v1/devices/{id}`, `DELETE /v1/devices/{id}`, `GET /v1/computers`,
`POST /v1/computers/{id}/grants`, `PUT /v1/devices/self/push`, `DELETE /v1/devices/self/push`, as
rotas de nova autenticação, `POST /v1/billing/store-purchase-intent` e
`POST /v1/billing/store-sync`. Qualquer outra rota de dispositivo retorna
`403 operation_not_allowed_for_device_kind`. Um celular não vincula nem altera computadores, não
decide aprovações e não abre o pagamento nem o portal da Stripe.

Um celular pode revogar a si mesmo e outros celulares da conta, sem ser administrador. Um desktop, uma CLI ou um navegador
como alvo retorna `403 device_kind_not_allowed`. A autorrevogação é a saída da conta no celular. Toda
revogação também apaga o registro push do dispositivo.

Um computador informa `version` e `capabilities` no handshake de cada vínculo de controle. O
Compozy Cloud só emite uma concessão para celular quando o computador informou `mobile_gate.v1` na última
conexão. Para os outros computadores, o pedido de concessão retorna `409 computer_update_required`.

Um celular só recebe concessão para a rota hospedada. O pedido de concessão para outra rota retorna
`403 operation_not_allowed_for_device_kind`, e o computador recusa a mesma concessão.

## Dispositivos, computadores e aprovações

Solicitações autenticadas por dispositivo enviam um token de acesso vinculado e uma nova prova `DPoP`.

| Endpoint                                       | Finalidade                                                                                     |
| ---------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| `GET /v1/account`                              | Consultar o perfil da conta, o uso do plano e o dispositivo solicitante                        |
| `GET /v1/devices`                              | Listar os dispositivos da conta e identificar o solicitante                                    |
| `PATCH /v1/devices/{id}`                       | Alterar o nome, a confiança administrativa ou as permissões de um dispositivo em um computador |
| `DELETE /v1/devices/{id}`                      | Revogar um dispositivo, todas as suas chaves e o registro push dele                            |
| `GET /v1/computers`                            | Listar computadores vinculados, seus endpoints diretos e o estado da conexão                   |
| `PATCH /v1/computers/{id}`                     | Alterar o nome ou a configuração de acesso remoto                                              |
| `DELETE /v1/computers/{id}`                    | Desvincular um computador e liberar a vaga                                                     |
| `POST /v1/computers/reservations`              | Reservar uma vaga ou revalidar `previous_reservation_id`                                       |
| `DELETE /v1/computers/reservations/{id}`       | Liberar uma reserva ainda não usada                                                            |
| `POST /v1/computers/link-tokens`               | Criar um token válido por dez minutos, com vínculo opcional a uma reserva                      |
| `POST /v1/computers/{id}/grants`               | Emitir uma autorização assinada para a `route` solicitada                                      |
| `GET /v1/approvals` e `GET /v1/approvals/{id}` | Consultar aprovações pendentes e resultados de decisões recentes                               |
| `POST /v1/approvals/{id}/decision`             | Encaminhar ao computador uma `decision_jws` assinada pelo dispositivo                          |
| `GET /v1/account/events`                       | Acompanhar alterações na conta por eventos enviados pelo servidor                              |

Um dispositivo administrador confiável pode mudar a confiança administrativa e as permissões ou revogar outro dispositivo. Para tomar uma decisão, a chave que assina a decisão também precisa de aprovação no computador. Uma resposta `202` confirma que a entrega foi aceita. Consulte `applied_result` ou aguarde `approval.applied` para saber o que o computador fez. Após reconectar um fluxo de eventos, consulte a conta e as aprovações que estava acompanhando.

O plano gratuito tem uma vaga. Um computador ativado ou uma reserva ativa ocupa essa vaga. Uma reserva dura 15 minutos. Revalidar uma reserva ativa retorna o mesmo ID. O Compozy Cloud consome a reserva na transação que vincula o computador. Uma nova autorização expira em 60 segundos. Ela contém a impressão digital da chave do dispositivo solicitante e a época de segurança da conta. As autorizações do plano gratuito permitem `direct` e `ssh`. O Compozy Pro acrescenta `cloud`.

## Ciclo de vida da conta

O Cloud envia avisos da conta e das rotas hospedadas no idioma do último login ou em inglês quando não há idioma salvo.

Use o token de acesso do dispositivo e DPoP com `PATCH /v1/account`. Envie `marketing_opt_in` e defina `source` como `sign_in`, `cli` ou `settings`. `GET /v1/account` inclui `recent_sign_ins` dos últimos sete dias. O link assinado em `GET /v1/email/unsubscribe?t=…` exibe um formulário de confirmação. Enviar o formulário ou usar o POST de um clique da RFC 8058 cancela a inscrição. O Compozy Cloud sincroniza o contato com o provedor de e-mail e repete as atualizações que falham.

Um dispositivo administrador pode iniciar a exclusão com `DELETE /v1/account` e `{"confirm_email":"…"}`. O Cloud retorna `202` com `state: "deleting"`, `subscription_cancelled` e `refund`. A transação de aceite revoga sessões e tokens, desativa os links de pagamento existentes e interrompe o acesso remoto. Um job do Cloud expira os pagamentos em aberto na Stripe e cancela o Pro antes de remover os recursos conectados e os dados da conta. Durante a exclusão e pelos 90 dias de retenção do registro de exclusão, a renovação informa `reauth_required` com o motivo `account_deleted`.

Um dispositivo `mobile` só pode iniciar a exclusão depois de uma nova autenticação nos últimos
10 minutos. Sem isso, `DELETE /v1/account` retorna `403 fresh_auth_required`. A resposta inclui
`store_subscription_active` (`apple` ou `google_play`) quando uma assinatura da loja continua. A loja
continua a cobrá-la até o titular cancelá-la na loja. A exclusão revoga o token da Apple e apaga o
assinante do RevenueCat. A linha da assinatura da loja fica como um registro sem conta, com o ID da transação em hash. Uma
restauração posterior com a mesma conta da loja a vincula à conta nova.

Uma conta suspensa recebe `403 account_suspended` nas operações da conta e `reauth_required` na revalidação de credenciais. O Cloud revoga as sessões e os tokens e envia um snapshot de segurança com a lista de dispositivos vazia. Quando a suspensão termina, os computadores vinculados podem recuperar o acesso na próxima revalidação.

## Cobrança

| Endpoint                                 | Autorização e comportamento                                                                                                              |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `POST /v1/billing/checkout`              | Token de acesso do dispositivo e DPoP. Envie `interval` como `month` ou `year`.                                                          |
| `POST /v1/billing/portal`                | Token de acesso do dispositivo e DPoP. Abre o portal do cliente da Stripe.                                                               |
| `POST /v1/billing/stripe-webhook`        | Assinatura da Stripe. Atualiza a assinatura atual com os dados da Stripe.                                                                |
| `POST /v1/billing/store-purchase-intent` | Token de acesso do dispositivo e DPoP. Expira os checkouts da Stripe em aberto e registra uma intenção de compra na loja por 15 minutos. |
| `POST /v1/billing/store-sync`            | Token de acesso do dispositivo e DPoP. Lê o assinante da conta no RevenueCat e retorna a conta.                                          |
| `POST /v1/billing/revenuecat-webhook`    | Segredo `Authorization` do RevenueCat. Lê o assinante novamente e aplica o evento uma única vez.                                         |
| `GET /billing/upgrade`                   | Login web próprio e seleção do plano.                                                                                                    |

O checkout e o portal retornam uma `url`. As consultas da conta retornam `payment_issue` e a `subscription` ativa. Ela inclui origem, periodicidade, fim do período, configuração de renovação e prazo de reembolso. Uma conta conectada pode ter acesso ao Pro pela Stripe ou por cortesia. Se a renovação falhar, `payment_issue` fica verdadeiro enquanto a Stripe tenta novamente e a conta mantém o Pro.

Abrir outro checkout expira o checkout anterior da conta que ainda estava aberto. Se a Stripe já tiver aceitado o pagamento, o Cloud registra a assinatura e informa `already_pro` para um plano Pro ativo.

O app do CompozyOS para celular vende o Pro pela App Store e pelo Google Play. Nesse caso, o `source` da assinatura é `apple` ou `google_play` e o `manage` é `store`. O `manage` é `stripe_portal` para a Stripe e `none` para uma cortesia. O checkout retorna `409 already_pro` com o campo `source` enquanto alguma origem dá acesso ao Pro. Enquanto uma intenção de compra na loja está aberta, o `source` é `store_pending`. Quando a Stripe e uma loja dão acesso ao Pro ao mesmo tempo, a assinatura da loja continua. O Cloud cancela a assinatura da Stripe na hora, reembolsa a parte não usada do último pagamento e envia um e-mail ao titular. Quando a App Store e o Google Play dão acesso ao Pro ao mesmo tempo, a assinatura mais antiga aparece como origem e o titular recebe um e-mail que explica como cancelar a outra.

Uma assinatura da loja dá acesso ao Pro até o fim do período pago ou do período de carência. O Cloud verifica os períodos encerrados a cada minuto e lê primeiro o assinante no RevenueCat, para que uma renovação atrasada mantenha o Pro. Se o RevenueCat não responder, vale o fim do período já salvo. O webhook do RevenueCat retorna `500` e não registra nada quando a leitura ou a gravação falha, e o RevenueCat envia o evento de novo.

Em `COMPOZY_CLOUD_REVENUECAT_API_KEY`, informe uma chave secreta da API do RevenueCat. Em `COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION`, informe o valor de `Authorization` do webhook. Defina as duas ou nenhuma. `COMPOZY_CLOUD_REVENUECAT_ENDPOINT` troca a origem da API em testes. Compras de sandbox nas lojas dão acesso ao Pro por padrão. Defina `COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES=false` para impedir isso. A reconciliação de hora em hora então remove o Pro das compras de sandbox.

Defina `COMPOZY_CLOUD_STRIPE_SECRET_KEY`, `COMPOZY_CLOUD_STRIPE_WEBHOOK_SECRET`, `STRIPE_PRICE_PRO_ANNUAL` e `STRIPE_PRICE_PRO_MONTHLY` no serviço do Cloud. Em `COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID`, informe o ID da configuração do portal do cliente dedicada a esse ambiente. Use o mesmo modo da Stripe para a chave de API, os preços, o endpoint de webhook e a configuração do portal. Configure o Managed Payments. No portal do cliente, permita trocar entre os planos mensal e anual, atualizar a forma de pagamento e cancelar ao fim do período. Configure o Smart Retries para cancelar a assinatura após a última tentativa.

Envie `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`, `invoice.paid`, `invoice.payment_failed`, `checkout.session.completed` e `checkout.session.expired` ao endpoint de webhook com assinatura. O Compozy Cloud confirma o recebimento de eventos de outros produtos da Stripe sem alterar os registros de cobrança. Quando uma assinatura existente do Compozy Pro deixa de usar os preços configurados, uma atualização do ciclo de vida ou uma reconciliação remove o acesso. A cada seis horas, o Cloud reconcilia as assinaturas da Stripe cuja última sincronização ocorreu antes desse intervalo. Ele ignora as assinaturas que já haviam terminado antes do início do intervalo.

## Relay de push para celulares

Um celular registra o token push e uma chave push atestada com `PUT /v1/devices/self/push`. A
atestação é um JWS compacto assinado pela chave do dispositivo. O `jwk` do cabeçalho precisa
corresponder a uma das impressões digitais das chaves do dispositivo. A época de segurança só muda
quando a chave push muda. Mudanças de token e de preferências valem no momento do repasse. Um
dispositivo que não é celular retorna `403 device_kind_not_mobile`. Uma atestação inválida retorna
`400 invalid_push_attestation`.

Um computador envia `POST /v1/computers/{id}/notifications` com a identidade do computador. Cada
envelope tem um `jwe` que só o celular decifra ou um `fallback` `named` ou `anonymous`. O Cloud
nunca recebe o texto aberto de um `jwe`. Ele mantém o `jwe` até a entrega ou por 10 minutos. Os IDs de
roteamento e o estado da entrega ficam guardados por mais 24 horas.

- O Cloud só repassa um envelope a um dispositivo `mobile` não revogado da mesma conta, com um
  registro que permite o tipo e não silencia o computador, em uma conta Pro.
- Um `(event_id, device_id)` repetido retorna o estado guardado.
- Um alerta mais novo substitui os alertas antigos na fila da mesma sessão.
- Um evento `resolved` apaga os alertas na fila do próprio pedido e descarta um alerta atrasado
  desse pedido por 10 minutos.
- `GET /v1/computers/{id}/notifications/{event_id}` retorna o resultado de cada dispositivo.

O Cloud envia ao APNs com uma chave de token. Defina `COMPOZY_CLOUD_APNS_KEY`,
`COMPOZY_CLOUD_APNS_KEY_ID`, `COMPOZY_CLOUD_APNS_TEAM_ID` e `COMPOZY_CLOUD_APNS_TOPIC`. Ele envia ao FCM
com a conta de serviço em `COMPOZY_CLOUD_FCM_CREDENTIALS`. Um token inválido apaga o registro. Um `429` ou `5xx` tenta de novo
com espera crescente por até 10 minutos.

## Autenticação e controle do computador

`POST /v1/computers/link` aceita nome, plataforma, versão, JWK pública Ed25519 e impressão digital da raiz TLS do computador. Também aceita um ID de instalação opcional para contar instalações ativas. Envie o token de vínculo como credencial bearer ou como `link_token` no corpo. Repetir o token com a mesma chave do computador retorna o `computer_id` e o `account_id` originais.

Um dispositivo conectado à conta pode criar o vínculo com uma prova da chave do computador em vez de um token de vínculo. O computador também pode usar a própria chave para atualizar seu registro e informar os endpoints diretos. Envie a prova em `X-Compozy-Computer-Proof`. A prova assina o método HTTP, a URL pública do Compozy Cloud, o hash SHA-256 do corpo da solicitação, o horário de emissão e um ID de uso único.

Conecte-se a `GET /v1/computers/control?computer_id=…` por WebSocket. Responda a `challenge` com um frame `authenticate` assinado pela chave do computador. O handshake informa `version` e `capabilities` do computador, e o Cloud os guarda a cada conexão. O primeiro frame autenticado é um `snapshot` assinado. Aplique-o e confirme a época dele antes de aceitar uma concessão. As concessões expiram em 15 minutos e são renovadas a cada 5 minutos. Se houver uma lacuna, envie `snapshot_request`. Ao receber `going_away`, reconecte-se para obter um novo snapshot de uma réplica pronta.

## Túneis hospedados

Um computador vinculado usa a prova da própria chave para provisionar ou consultar o túnel hospedado em `POST /v1/computers/{id}/tunnel`. A resposta contém `hostname`, `connector_token` e `mode`. Trate o token do conector como um segredo. Durante o período de retenção após o fim do Pro, um túnel mantido pode retornar `mode: "entitlement_only"`. Nesse modo, `GET /remote/v1/browser/status` informa `plan_required`.

Quando o Pro termina, o computador vinculado e ativado usado mais recentemente mantém a vaga gratuita nas rotas diretas e SSH. Os demais computadores ativados mostram **Requer Pro**. Use [a página de assinatura na nuvem](https://cloud.compozy.com/billing/upgrade) para restaurar o plano. Por sete dias, a URL hospedada salva permite ao titular assinar o Pro e voltar ao mesmo nome de host. Durante esse intervalo, as chamadas de API hospedadas e as entregas de webhooks retornam `402 plan_required`. Após sete dias, o Cloud exclui o túnel mantido.

Por padrão, o Compozy Pro inclui dez rotas hospedadas. O Cloud reserva uma vaga antes do provisionamento. Uma solicitação acima do limite da conta retorna `cloud_routes_limit_reached`. Desativar a rota hospedada remove o túnel com `DELETE /v1/computers/{id}/tunnel`. Desvincular o computador também exclui o túnel. O Cloud remove os túneis após 14 dias offline.

Se o operador do serviço remover uma rota hospedada por abuso, o provisionamento retorna `403 hosted_route_taken_down`. Para tratar de uma rota removida, entre em contato pelo e-mail support@compozy.com.

Para comunicar o uso indevido de um endereço `*.compozy.run`, [denuncie o abuso de uma rota hospedada](https://compozy.com/pt-BR/abuse).

Consulte o nome do host atribuído na lista de computadores da conta. A conexão de controle envia atualizações `peers` com as outras rotas hospedadas ativas da conta.
