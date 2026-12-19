package mcpoauthpage

import (
	"fmt"
	"strings"
	"time"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
)

func (v *view) localizePortuguese(page Page) {
	v.Time = page.Now.Format("15:04")
	v.Eyebrow = "Login no servidor MCP"
	name := "o servidor"
	if v.Server != nil {
		name = v.Server.Name
		v.Eyebrow = name + " · Servidor MCP"
	}
	v.StatusHint = "Nada foi salvo"
	v.StatusWord = "Não conectado"
	switch page.Outcome {
	case OutcomeConnected:
		v.Title = "Conexão estabelecida com " + name
		v.Detail = "Os agentes do CompozyOS já podem usar as ferramentas deste servidor. Você pode fechar esta aba."
		v.StatusHint = "Você pode fechar esta aba"
		v.StatusWord = "Conectado"
		v.Availability = portugueseAvailability(page.Scope, page.ProjectName)
		v.Renewal = portugueseRenewal(page)
	case OutcomeDeclined:
		v.Title = "Acesso negado"
		if v.Server != nil {
			v.Title = name + " não concedeu acesso"
		}
		v.Detail = "O login foi cancelado ou recusado. Nada mudou no CompozyOS. Tente novamente nas configurações do servidor."
	case OutcomeExpired:
		v.Title = "Este link de login expirou"
		v.Detail = fmt.Sprintf("O link vale por %d minutos e só pode ser usado uma vez. "+
			"Inicie outro login nas configurações do servidor no CompozyOS.", int(mcpauth.DefaultLoginSessionTTL/time.Minute))
		v.StatusWord = "Link expirado"
	case OutcomeChanged:
		v.Title = "As configurações do servidor mudaram durante o login"
		if v.Server != nil {
			v.Title = "As configurações de " + name + " mudaram durante o login"
		}
		v.Detail = "O CompozyOS cancelou este login para manter as novas configurações. Entre novamente para concluir."
	case OutcomeUnavailable:
		v.Title = "O CompozyOS não conseguiu concluir o login"
		v.Detail = "O runtime ainda não estava disponível. Abra o CompozyOS, aguarde a inicialização e entre novamente."
	default:
		v.Title = "Login incompleto"
		v.StatusWord = "Falha"
		v.Detail = "O CompozyOS não conseguiu concluir o login. Tente novamente ou entre manualmente nas configurações do servidor."
	}
}

func portugueseAvailability(scope mcpauth.Scope, projectName string) string {
	switch scope {
	case mcpauth.ScopeUser:
		return "Todos os projetos"
	case mcpauth.ScopeProfile:
		return "Todos os projetos deste perfil"
	case mcpauth.ScopeWorkspace, mcpauth.ScopeWorkspaceProfile:
		project := "Este projeto"
		if strings.TrimSpace(projectName) != "" {
			project = "Projeto · " + projectName
		}
		if scope == mcpauth.ScopeWorkspaceProfile {
			project += ", neste perfil"
		}
		return project
	default:
		return ""
	}
}

func portugueseRenewal(page Page) string {
	if page.Refreshable {
		return "Renovação automática"
	}
	if page.ExpiresAt == nil {
		return ""
	}
	left := page.ExpiresAt.Sub(page.Now)
	switch {
	case left < time.Minute:
		return "Expira em menos de um minuto"
	case left < 2*time.Minute:
		return "Expira em 1 minuto"
	case left < time.Hour:
		return fmt.Sprintf("Expira em %d minutos", int(left/time.Minute))
	case left < 2*time.Hour:
		return "Expira em 1 hora"
	case left < 48*time.Hour:
		return fmt.Sprintf("Expira em %d horas", int(left/time.Hour))
	default:
		return "Expira em " + page.ExpiresAt.In(page.Now.Location()).Format("02/01")
	}
}
