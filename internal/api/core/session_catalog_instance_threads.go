package core

import (
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const sessionCatalogInstanceThreadsInvalid = "instance_threads: must be include, exclude or only"

// applySessionCatalogInstanceThreads reads instance_threads into query and
// reports false after answering an unsupported value. exclude already removes
// every main, so it wins over exclude_instance_main; only ignores that flag.
func applySessionCatalogInstanceThreads(c *gin.Context, query *session.ListQuery) bool {
	switch contract.SessionCatalogInstanceThreads(strings.TrimSpace(c.Query("instance_threads"))) {
	case "", contract.SessionCatalogInstanceThreadsInclude:
		query.InstanceThreads = store.SessionInstanceThreadsInclude
	case contract.SessionCatalogInstanceThreadsExclude:
		query.InstanceThreads = store.SessionInstanceThreadsExclude
	case contract.SessionCatalogInstanceThreadsOnly:
		query.InstanceThreads = store.SessionInstanceThreadsOnly
		query.ExcludeInstanceMain = false
	default:
		c.JSON(http.StatusBadRequest, contract.ErrorPayload{
			Code: "invalid_request", Error: sessionCatalogInstanceThreadsInvalid,
		})
		return false
	}
	return true
}

// sessionCatalogInstanceThreadsEcho names the mode a catalog response applied.
func sessionCatalogInstanceThreadsEcho(mode store.SessionInstanceThreads) contract.SessionCatalogInstanceThreads {
	if mode == store.SessionInstanceThreadsInclude {
		return contract.SessionCatalogInstanceThreadsInclude
	}
	return contract.SessionCatalogInstanceThreads(mode)
}
