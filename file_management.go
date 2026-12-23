package photos

import sdk "github.com/beamfall/plugin-sdk"

func fileManagementSpec() *sdk.FileManagementSpec {
	return &sdk.FileManagementSpec{
		StorageBacked:  true,
		FolderUnitMode: "none",
		Presets: []sdk.NamingPresetSpec{
			{
				ID:          "iso-date-tree",
				DisplayName: sdk.LocaleString{"en": "ISO Date Tree", "fr": "Arborescence par date ISO"},
				Template:    "{media.capture-date|year}/{media.capture-date|iso}/{origStem}.{ext}",
				Default:     true,
			},
			{
				ID:          "year-month-album",
				DisplayName: sdk.LocaleString{"en": "Year / Month / Album", "fr": "Année / Mois / Album"},
				Template:    "{media.capture-date|year}/{media.capture-date|month}[/{media.album}]/{origStem}.{ext}",
			},
			{
				ID:          "year-place",
				DisplayName: sdk.LocaleString{"en": "Year / Place", "fr": "Année / Lieu"},
				Template:    "{media.capture-date|year}[/{media.place}]/{origStem}.{ext}",
			},
			{
				ID:          "preserve-camera-stem",
				DisplayName: sdk.LocaleString{"en": "Preserve Camera Stem", "fr": "Conserver le nom d'origine"},
				Template:    "[{media.capture-date|year}/]{origStem}.{ext}",
			},
		},
		CompanionSidecars: []sdk.CompanionSidecarSpec{
			{
				Kind:            "metadata",
				MatchMode:       "stem-exact",
				Extensions:      []string{"xmp"},
				RenameWithMedia: true,
			},
			{
				Kind:            "metadata",
				MatchMode:       "stem-dot",
				Extensions:      []string{"xmp"},
				RenameWithMedia: true,
			},
			{
				Kind:            "auxiliary",
				MatchMode:       "stem-exact",
				Extensions:      []string{"aae"},
				RenameWithMedia: true,
			},
			{
				Kind:            "interactive",
				MatchMode:       "stem-exact",
				Extensions:      []string{"mov"},
				RenameWithMedia: true,
			},
			{
				Kind:            "auxiliary",
				MatchMode:       "stem-exact",
				Extensions:      []string{"thm", "lrv"},
				RenameWithMedia: true,
			},
		},
		TagWriteback: &sdk.TagWritebackSpec{
			Formats: []string{"xmp-sidecar", "exif", "xmp-embedded"},
			FieldMappings: []sdk.TagFieldMappingSpec{
				{
					Source:     "media.caption",
					FormatKeys: map[string]string{"xmp-sidecar": "dc:description", "xmp-embedded": "dc:description", "exif": "ImageDescription"},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source:     "media.keywords",
					FormatKeys: map[string]string{"xmp-sidecar": "dc:subject", "xmp-embedded": "dc:subject"},
					MultiValue: "repeat",
					Writable:   true,
				},
				{
					Source:     "media.rating",
					FormatKeys: map[string]string{"xmp-sidecar": "xmp:Rating", "xmp-embedded": "xmp:Rating"},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source:     "media.place",
					FormatKeys: map[string]string{"xmp-sidecar": "photoshop:City", "xmp-embedded": "photoshop:City"},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source:     "media.capture-date",
					FormatKeys: map[string]string{"exif": "DateTimeOriginal", "xmp-sidecar": "exif:DateTimeOriginal", "xmp-embedded": "exif:DateTimeOriginal"},
					MultiValue: "first",
					Writable:   true,
				},
			},
		},
		HygieneRules: &sdk.DiskHygieneSpec{
			JunkGlobs:             []string{"Thumbs.db", ".DS_Store"},
			FlagUnmatchedSidecars: true,
		},
	}
}
