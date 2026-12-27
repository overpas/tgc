//go:build standin

package speech

import "os"

func defaultModels() []model {
	base := os.Getenv("TGC_STANDIN_SPEECH_MODELS")

	return []model{
		{
			file:    speechModelFile,
			address: base + "/" + speechModelFile,
			sum:     "55f61d74f23daceeaeea77c4062dfebe4cc5154cbf066e1d6b3d274b76794508",
			size:    int64(len("tgc stand-in speech model\n")),
		},
		{
			file:    detectorModelFile,
			address: base + "/" + detectorModelFile,
			sum:     "a848642aec238ab8e735b9e9a93916349364a9adee5d1eac6e995b46e55f47de",
			size:    int64(len("tgc stand-in speech detector\n")),
		},
	}
}
