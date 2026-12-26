//go:build !standin

package speech

const (
	modelHost          = "https://huggingface.co/"
	speechModelBytes   = 487601967
	detectorModelBytes = 885098
)

func defaultModels() []model {
	return []model{
		{
			file: speechModelFile,
			address: modelHost + "ggerganov/whisper.cpp/resolve/" +
				"5359861c739e955e79d9a303bcbc70fb988958b1/" + speechModelFile,
			sum:  "1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b",
			size: speechModelBytes,
		},
		{
			file: detectorModelFile,
			address: modelHost + "ggml-org/whisper-vad/resolve/" +
				"9ffd54a1e1ee413ddf265af9913beaf518d1639b/" + detectorModelFile,
			sum:  "29940d98d42b91fbd05ce489f3ecf7c72f0a42f027e4875919a28fb4c04ea2cf",
			size: detectorModelBytes,
		},
	}
}
