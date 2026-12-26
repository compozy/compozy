package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/spec"
	"github.com/compozy/compozy/internal/codegen/sdkgo"
	"github.com/compozy/compozy/internal/loop/dsl"
)

const sdkJSONName = "json"

const (
	sdkDirectory      = "sdk"
	sdkClientPackage  = "client"
	sdkKindWebSocket  = "websocket"
	sdkKindPrompt     = "prompt"
	sdkKindSSE        = "sse"
	sdkParamString    = "string"
	sdkParamArray     = "array"
	sdkParamInteger   = "integer"
	sdkParamBoolean   = "boolean"
	sdkContentTypeSSE = "text/event-stream"
)

func sdkClientPathFor(openapiPath string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(openapiPath)), sdkDirectory, "go", sdkClientPackage)
}

func generateSDKClient() (sdkgo.Result, error) {
	ops, err := sdkClientOperations(spec.Operations())
	if err != nil {
		return sdkgo.Result{}, err
	}
	return sdkgo.GenerateClient(ops, sdkgo.ClientOptions{
		PackageName: sdkClientPackage,
		// The server validates presence on decode. Clients always encode the revision as a JSON string.
		StringTypes: map[reflect.Type]bool{reflect.TypeFor[contract.TerminalIdleRevision](): true},
		PromptOrigin: sdkgo.ClientPromptOrigin{
			Type:          reflect.TypeFor[contract.PromptOriginMeta](),
			ExtensionKind: acp.PromptOriginKindExtension,
			ComponentKind: acp.PromptOriginKindComponent,
		},
		Types: []sdkgo.ClientType{
			{Name: "SendPromptResultPayload", Value: contract.SendPromptResultPayload{}},
			{Name: "ReviewDecision", Value: dsl.ReviewDecision("")},
		},
	})
}

func sdkClientOperations(registry []spec.OperationSpec) ([]sdkgo.ClientOperation, error) {
	ops := make([]sdkgo.ClientOperation, 0, len(registry))
	for _, source := range registry {
		if source.OperationID == "sendSessionPrompt" || sdkOperationKind(source) == sdkKindWebSocket {
			continue
		}
		op := sdkgo.ClientOperation{
			ID: source.OperationID, Method: source.Method, Path: source.Path,
			Summary: source.Summary, Stability: source.Stability,
			Kind: sdkgo.ClientOperationJSON, RequestBody: source.RequestBody,
			RequestContentType: source.RequestContentType,
		}
		for _, parameter := range source.Parameters {
			kind, err := sdkParameterType(parameter)
			if err != nil {
				return nil, fmt.Errorf("operation %s: %w", source.OperationID, err)
			}
			name := ""
			if parameter.In == "query" && parameter.Name == "last_event_id" {
				name = "LastEventIDQuery"
			}
			op.Params = append(op.Params, sdkgo.ClientParam{
				GoName: name,
				Name:   parameter.Name, In: parameter.In, Required: parameter.Required,
				GoType: kind, Enum: parameter.Enum,
			})
		}
		seenResponses := make(map[reflect.Type]bool)
		for _, response := range source.Responses {
			if response.Status < 200 || response.Status >= 300 {
				continue
			}
			op.ResponseContentType = response.ContentType
			if response.ContentType == sdkContentTypeSSE {
				op.Kind = sdkgo.ClientOperationSSE
			}
			// Reflection only adapts compile-time DTO types during code generation.
			for _, bodyType := range response.BodyTypes() {
				if seenResponses[bodyType] {
					continue
				}
				seenResponses[bodyType] = true
				value := reflect.Zero(bodyType).Interface()
				op.ResponseVariants = append(op.ResponseVariants, value)
			}
			if sdkBinaryResponse(response.ContentType) {
				op.Response = []byte{}
				op.ResponseVariants = nil
			}
		}
		if len(op.ResponseVariants) == 1 {
			op.Response = op.ResponseVariants[0]
			op.ResponseVariants = nil
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func sdkBinaryResponse(contentType string) bool {
	return contentType != "" && contentType != "application/json" && contentType != sdkContentTypeSSE
}

func sdkParameterType(parameter spec.ParameterSpec) (string, error) {
	switch parameter.Kind {
	case "", sdkParamString:
		return sdkParamString, nil
	case sdkParamArray:
		return "[]string", nil
	case sdkParamBoolean:
		return "bool", nil
	case sdkParamInteger:
		if parameter.Format == "int64" {
			return "int64", nil
		}
		return "int", nil
	default:
		return "", fmt.Errorf("unsupported parameter %s type %q", parameter.Name, parameter.Kind)
	}
}

func sdkOperationKind(operation spec.OperationSpec) string {
	if operation.OperationID == "sendSessionPrompt" {
		return sdkKindPrompt
	}
	upgrade, httpSuccess := false, false
	for _, response := range operation.Responses {
		if response.ContentType == sdkContentTypeSSE {
			return sdkKindSSE
		}
		if response.Status == 101 {
			upgrade = true
		}
		if response.Status >= 200 && response.Status < 300 {
			httpSuccess = true
		}
	}
	if strings.Contains(operation.Stream, sdkKindSSE) {
		return sdkKindSSE
	}
	// An optional upgrade must preserve the ordinary HTTP method.
	if upgrade && !httpSuccess {
		return sdkKindWebSocket
	}
	return sdkJSONName
}
