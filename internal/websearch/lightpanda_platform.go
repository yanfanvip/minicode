package websearch

import "runtime"

const lightpandaReleaseVersion = "0.3.2"

const lightpandaReleaseBase = "https://github.com/lightpanda-io/browser/releases/download/" + lightpandaReleaseVersion + "/"

type lightpandaAsset struct {
	fileName string
	url      string
	sha256   string
}

func lightpandaAssetForPlatform() (lightpandaAsset, bool) {
	switch runtime.GOOS {
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return lightpandaAsset{
				fileName: "lightpanda",
				url:      lightpandaReleaseBase + "lightpanda-x86_64-linux",
				sha256:   "8eccc899b00a2b3fef31af89836a05e1ebf177c057ff31dd5b6999f9829a60f6",
			}, true
		case "arm64":
			return lightpandaAsset{
				fileName: "lightpanda",
				url:      lightpandaReleaseBase + "lightpanda-aarch64-linux",
				sha256:   "90599d12de4dce6671c19cd7fe58d10780bd99411964503589f364d923724cc1",
			}, true
		}
	case "darwin":
		switch runtime.GOARCH {
		case "amd64":
			return lightpandaAsset{
				fileName: "lightpanda",
				url:      lightpandaReleaseBase + "lightpanda-x86_64-macos",
				sha256:   "75a52faac4c920516bb683bd42d3b1c33e683defa956e3e24f60f5c1211741a3",
			}, true
		case "arm64":
			return lightpandaAsset{
				fileName: "lightpanda",
				url:      lightpandaReleaseBase + "lightpanda-aarch64-macos",
				sha256:   "70cbe11ee529a9f032e7899abdea6341bc5350a8a5e60b642e8c27d76b980d2c",
			}, true
		}
	}
	return lightpandaAsset{}, false
}
