// Package localmodel downloads, verifies, and serves the speech-to-text model that runs in the browser.
package localmodel

import "fmt"

const (
	// ModelRepo is the Hugging Face repository of the ONNX export of Whisper large-v3 turbo.
	ModelRepo = "onnx-community/whisper-large-v3-turbo"
	// ModelRevision pins the repository commit, so the files never change under a stored hash.
	ModelRevision = "360ebcde2559d60bb474678be3c1de9ef347d01a"
	// RuntimeVersion is the onnxruntime-web build the bundled transformers.js release expects.
	RuntimeVersion = "1.31.0-dev.20260914-8d85527a0"
	// ModelPrefix and RuntimePrefix name the two trees under the store and the served file paths.
	ModelPrefix   = "model/"
	RuntimePrefix = "runtime/"
)

// File is one download with the digest it must match before it is kept.
type File struct {
	Name   string
	URL    string
	SHA256 string
	Size   int64
}

// Files lists every file the browser engine loads; nothing outside this list is downloaded or served.
func Files() []File {
	model := func(path, sum string, size int64) File {
		return File{
			Name:   ModelPrefix + path,
			URL:    fmt.Sprintf("https://huggingface.co/%s/resolve/%s/%s", ModelRepo, ModelRevision, path),
			SHA256: sum,
			Size:   size,
		}
	}
	runtime := func(name, sum string, size int64) File {
		return File{
			Name:   RuntimePrefix + name,
			URL:    fmt.Sprintf("https://cdn.jsdelivr.net/npm/onnxruntime-web@%s/dist/%s", RuntimeVersion, name),
			SHA256: sum,
			Size:   size,
		}
	}
	return []File{
		model("config.json", "35cd83669f75bc2867f3b3a4461850392d5e308cd6ea951c3700539883c28df1", 1332),
		model("generation_config.json", "16f95291d2f47c944d3c2b19390bba7965666555c1ea2a0bdc850d1fab45612f", 3897),
		model("preprocessor_config.json", "7ccc62c6f2765af1f3b46c00c9b5894426835a05021c8b9c01eecb6dfb542711", 340),
		model("tokenizer.json", "6d8cbd7cd0d8d5815e478dac67b85a26bbe77c1f5e0c6d76d1ce2abc0e5f21ca", 2480617),
		model("tokenizer_config.json", "844b642c73a91359722f47b35705f7174686df33d252695d8572cf9ac03a6389", 282843),
		model(
			"onnx/encoder_model_q4f16.onnx",
			"aafd3383f1aa372db0825a885730ebbbae7e34871ec0460428663c69641a63d0",
			369974078,
		),
		model(
			"onnx/decoder_model_merged_q4f16.onnx",
			"45981cdd958a4c8e1447839850d2e6e27e30974ccbe31b4a1e5ebe9ad8965a5f",
			193505017,
		),
		runtime(
			"ort-wasm-simd-threaded.asyncify.mjs",
			"0966b6105cd936744498aa60df7a22cbd47af3374dbc64a9ab561c08a71e3611",
			53057,
		),
		runtime(
			"ort-wasm-simd-threaded.asyncify.wasm",
			"49871f5a4409519797e127440868a6d1923339d9185907f301a5b2a1d90af082",
			26861777,
		),
	}
}

// TotalBytes is the download size shown before the user agrees to it.
func TotalBytes(files []File) int64 {
	var total int64
	for _, file := range files {
		total += file.Size
	}
	return total
}
