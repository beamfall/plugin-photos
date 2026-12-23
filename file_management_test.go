package photos

import (
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
	"github.com/beamfall/plugin-sdk/filetemplate"
	"github.com/beamfall/plugin-sdk/sdktest"
)

func TestFileManagementConformance(t *testing.T) {
	b := Bundle()
	if err := sdk.ValidateBundle(b); err != nil {
		t.Fatalf("sdk.ValidateBundle: %v", err)
	}

	sdktest.RunFileManagementConformance(t, b, []sdktest.FileManagementFixture{
		{
			Name:     "iso date tree full context",
			PresetID: "iso-date-tree",
			Context: filetemplate.Context{
				OrigStem: "IMG_4821",
				Ext:      "heic",
				MediaFields: map[string]string{
					"capture-date": "2024-07-14T18:30:00Z",
				},
			},
			WantPath: "2024/2024-07-14/IMG_4821.heic",
		},
		{
			Name:     "iso date tree missing required capture date",
			PresetID: "iso-date-tree",
			Context: filetemplate.Context{
				OrigStem: "IMG_4821",
				Ext:      "jpg",
			},
			WantPath:            "IMG_4821.jpg",
			WantMissingRequired: true,
		},
		{
			Name:     "year month album with album",
			PresetID: "year-month-album",
			Context: filetemplate.Context{
				OrigStem: "DSC01024",
				Ext:      "arw",
				MediaFields: map[string]string{
					"capture-date": "2024-07-14",
					"album":        "Paris: Summer Trip",
				},
			},
			WantPath: "2024/07/Paris - Summer Trip/DSC01024.arw",
		},
		{
			Name:     "year month album collapses when album absent",
			PresetID: "year-month-album",
			Context: filetemplate.Context{
				OrigStem: "DSC01025",
				Ext:      "jpg",
				MediaFields: map[string]string{
					"capture-date": "2024-07-14",
				},
			},
			WantPath: "2024/07/DSC01025.jpg",
		},
		{
			Name:     "year place with place",
			PresetID: "year-place",
			Context: filetemplate.Context{
				OrigStem: "PXL_20240506_141516",
				Ext:      "jpg",
				MediaFields: map[string]string{
					"capture-date": "2024-05-06",
					"place":        "Kyoto, Japan",
				},
			},
			WantPath: "2024/Kyoto, Japan/PXL_20240506_141516.jpg",
		},
		{
			Name:     "year place collapses when place absent",
			PresetID: "year-place",
			Context: filetemplate.Context{
				OrigStem: "PXL_20240506_141517",
				Ext:      "jpg",
				MediaFields: map[string]string{
					"capture-date": "2024-05-06",
				},
			},
			WantPath: "2024/PXL_20240506_141517.jpg",
		},
		{
			Name:     "preserve camera stem with year",
			PresetID: "preserve-camera-stem",
			Context: filetemplate.Context{
				OrigStem: "IMG_9901",
				Ext:      "mov",
				MediaFields: map[string]string{
					"capture-date": "2023-12-25",
				},
			},
			WantPath: "2023/IMG_9901.mov",
		},
		{
			Name:     "preserve camera stem without capture date",
			PresetID: "preserve-camera-stem",
			Context: filetemplate.Context{
				OrigStem: "IMG_9902",
				Ext:      "heic",
			},
			WantPath: "IMG_9902.heic",
		},
	})
}
