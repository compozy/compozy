import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterEach, beforeEach, expect, it } from "vitest";

import { readDaemonCodes, validateDaemonCodes } from "../daemon-codes.ts";

const source = `package core

// A comment is not a source: Code: "only_comment".
const CodeProviderOff = "provider_off"

var ErrNameTaken = errors.New("name_taken")

func refusalCode(err error) string {
	return "result_refused"
}

func respond(c *gin.Context) {
	status, code := http.StatusConflict, "pair_refused"
	c.JSON(status, contract.ErrorPayload{Code: code, Error: "Sentence."})
	c.JSON(409, contract.ErrorPayload{Code: "field_refused", Error: "field_refused"})
	_ = panelError(http.StatusNotFound, "call_refused", "Sentence.")
}
`;

let root: string;

function write(path: string, text: string) {
  mkdirSync(join(root, path, ".."), { recursive: true });
  writeFileSync(join(root, path), text);
}

function writeCatalog(locale: string, codes: readonly string[]) {
  const messages = Object.fromEntries(codes.map(code => ["daemon_errors_" + code, "Sentence."]));
  write(`packages/i18n/messages/daemon_errors/${locale}.json`, JSON.stringify(messages));
}

beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "compozy-daemon-codes-"));
  write("internal/api/core/errors.go", source);
  write("internal/api/core/errors_test.go", 'var payload = Payload{Code: "only_test"}');
});

afterEach(() => {
  rmSync(root, { recursive: true, force: true });
});

it("Should read each error code of the Go source with its place", () => {
  const file = "internal/api/core/errors.go";
  expect(Object.fromEntries(readDaemonCodes(root))).toEqual({
    provider_off: `${file}:4`,
    name_taken: `${file}:6`,
    result_refused: `${file}:9`,
    pair_refused: `${file}:13`,
    field_refused: `${file}:15`,
    call_refused: `${file}:16`,
  });
});

it("Should name each code without a sentence and each exception that has no use", () => {
  const codes = Array.from(readDaemonCodes(root).keys());
  writeCatalog("en", codes);
  writeCatalog("pt-BR", codes);
  expect(validateDaemonCodes(root, [])).toBe(codes.length);

  writeCatalog(
    "pt-BR",
    codes.filter(code => code !== "name_taken")
  );
  expect(() => validateDaemonCodes(root, [])).toThrow(
    "name_taken (internal/api/core/errors.go:6): add daemon_errors_name_taken to packages/i18n/messages/daemon_errors/pt-BR.json."
  );

  const others = codes.filter(code => code !== "name_taken");
  writeCatalog("en", others);
  expect(validateDaemonCodes(root, ["name_taken"])).toBe(codes.length);
  expect(() => validateDaemonCodes(root, ["name_taken", "call_refused"])).toThrow(
    "call_refused: remove it from codesWithoutSentence, because it has a sentence."
  );
  expect(() => validateDaemonCodes(root, ["name_taken", "old_refusal"])).toThrow(
    "old_refusal: remove it from codesWithoutSentence, because the Go source does not have it."
  );
});
