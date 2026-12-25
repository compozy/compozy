package cli

import (
	"os"
	"strings"

	"github.com/spf13/cobra"
)

const messageFileFlagName = "message-file"

// addMessageFileFlag adds the file form of a message. A shell does not change the quotes and the line
// breaks of a file, and a long text does not fit in an argument.
func addMessageFileFlag(cmd *cobra.Command) {
	cmd.Flags().String(messageFileFlagName, "", "Read the message from a file, or from standard input with -")
}

// messageFromFile returns the text of --message-file, or the given text without the flag.
func messageFromFile(cmd *cobra.Command, text string) (string, error) {
	if !cmd.Flags().Changed(messageFileFlagName) {
		return text, nil
	}
	path, err := cmd.Flags().GetString(messageFileFlagName)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", cliErrorf("cli: --message-file must not be blank")
	}
	var body []byte
	if path == "-" {
		body, err = readCommandInput(cmd.Context(), cmd.InOrStdin(), "cli: read stdin")
	} else if body, err = os.ReadFile(path); err != nil {
		err = wrapCLIError("cli: read message file %q", err, path)
	}
	if err != nil {
		return "", err
	}
	message := strings.TrimRight(string(body), "\r\n")
	if strings.TrimSpace(message) == "" {
		return "", cliErrorf("cli: message file %q is empty", path)
	}
	return message, nil
}

// validateSessionMessageArgs accepts a session ID with the message as an argument or as --message-file.
func validateSessionMessageArgs(cmd *cobra.Command, args []string) error {
	fromFile := cmd.Flags().Changed(messageFileFlagName)
	switch {
	case fromFile && len(args) == 2:
		return cliErrorf("cli: use either the message argument or --message-file, not both")
	case fromFile && len(args) != 1, !fromFile && len(args) != 2:
		return cliErrorf(
			"cli: give one session ID and one message, or --message-file. Arguments received: %d", len(args),
		)
	default:
		return nil
	}
}

// sessionMessageArgs puts the text of --message-file in the place of the message argument.
func sessionMessageArgs(cmd *cobra.Command, args []string) ([]string, error) {
	if !cmd.Flags().Changed(messageFileFlagName) {
		return args, nil
	}
	message, err := messageFromFile(cmd, "")
	if err != nil {
		return nil, err
	}
	return []string{args[0], message}, nil
}
