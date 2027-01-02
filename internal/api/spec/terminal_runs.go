package spec

import "github.com/compozy/compozy/internal/api/contract"

func terminalRunProjection() ParameterSpec {
	return boolQueryParam("include_run", "Include run numbers and terminals that a restart ended")
}

func terminalRunAgainOperation(transports []Transport, workspace, id ParameterSpec) OperationSpec {
	return terminalOperation(httpMethodPost, terminalPath+"/{id}/run-again", "runTerminalAgain",
		"Start the recorded command in the same terminal", transports, withProfileSelector(workspace, id),
		contract.TerminalRunAgainRequest{}, []ResponseSpec{
			{Status: 200, Description: "Started terminal", Body: contract.TerminalResponse{}},
			terminalErrorResponse(403, "Permission denied or credential approval pending"),
			terminalErrorResponse(404, "Terminal not found"),
			terminalErrorResponse(409, "Run, profile or credential owner unavailable"),
			terminalErrorResponse(422, "Invalid launch request"),
			terminalErrorResponse(429, "Credential request limit reached"),
		})
}

func terminalDismissOperation(transports []Transport, workspace, id ParameterSpec) OperationSpec {
	run := intQueryParam("run", "Run number of the ended terminal")
	run.Required = true
	return terminalOperation(
		httpMethodDelete,
		terminalPath+"/{id}/record",
		"dismissTerminalRecord",
		"Delete the ended terminal and its saved output",
		transports,
		withProfileSelector(workspace, id, run),
		nil,
		[]ResponseSpec{
			{Status: 204, Description: "Deleted terminal record"},
			terminalErrorResponse(404, "Terminal not found"),
		},
	)
}

func terminalRestartableOperation(transports []Transport, workspace, id ParameterSpec) OperationSpec {
	return terminalOperation(httpMethodPatch, terminalPath+"/{id}", "setTerminalRestartable",
		"Set automatic restart for a terminal command", transports, withProfileSelector(workspace, id),
		contract.TerminalRestartableRequest{}, []ResponseSpec{
			{Status: 200, Description: "Updated terminal", Body: contract.TerminalResponse{}},
			terminalErrorResponse(404, "Terminal not found"),
		})
}
