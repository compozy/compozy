package cli

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

func browserJournalDownload(
	cmd *cobra.Command,
	transport browserTransport,
	path, out string,
	query url.Values,
) (err error) {
	if out == "" {
		return errors.New("specify a destination with --out")
	}
	c, ok := transport.(*daemonClient)
	if !ok {
		return errors.New("this client cannot download a browser journal")
	}
	resp, err := c.doRequestWithCredentials(
		cmd.Context(),
		http.MethodGet,
		path,
		query,
		nil,
		"",
		clientAgentCredentials(cmd.Context()),
	)
	if err != nil {
		return err
	}
	defer mergeResponseBodyCloseError(&err, resp, http.MethodGet, path)
	return saveBrowserResponse(cmd, resp, out)
}

func browserUpload(cmd *cobra.Command, transport browserTransport, path, chooser string, files []string) (err error) {
	c, ok := transport.(*daemonClient)
	if !ok {
		return errors.New("this client cannot upload browser files")
	}
	if chooser == "" {
		return errors.New("specify the active file chooser with --chooser-id")
	}
	reader, writer := io.Pipe()
	form := multipart.NewWriter(writer)
	contentType := form.FormDataContentType()
	done := make(chan error, 1)
	go func() {
		err := writeBrowserForm(form, chooser, files)
		if err == nil {
			err = form.Close()
		}
		done <- errors.Join(err, writer.CloseWithError(err))
	}()
	ctx := cmd.Context()
	resp, requestErr := c.doRequestWithReaderAndClient(ctx, clientReaderRequest{
		Method:      http.MethodPost,
		Path:        path,
		Body:        reader,
		ContentType: contentType,
		Credentials: clientAgentCredentials(ctx),
		Client:      c.httpClient,
	})
	closeErr := reader.Close()
	writeErr := <-done
	if resp != nil {
		defer mergeResponseBodyCloseError(&err, resp, http.MethodPost, path)
	}
	if requestErr != nil {
		return errors.Join(requestErr, writeErr, closeErr)
	}
	if resp.StatusCode >= 300 {
		return readAPIError(resp)
	}
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := c.decodeJSONResponse(ctx, http.MethodPost, path, resp, &raw); err != nil {
		return err
	}
	return browserOutput(cmd, raw)
}

func writeBrowserForm(form *multipart.Writer, chooser string, files []string) error {
	if err := form.WriteField("chooser_id", chooser); err != nil {
		return err
	}
	var total int64
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		total += info.Size()
		if !info.Mode().IsRegular() || info.Size() > 50<<20 || total > 256<<20 {
			return errors.New("select regular files within the browser upload limits")
		}
		part, err := form.CreateFormFile("files", filepath.Base(path))
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.CopyN(part, f, info.Size())
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
}
