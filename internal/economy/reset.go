package economy

import (
	"encoding/json"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

var sectionsRebuiltOnReset = []string{"pvp"}

func ResetProgress(c *catalog.Catalog, record *profile.Record, now time.Time) error {
	clean, err := profile.WithoutKeysReadAsOthers(record.Profile)
	if err != nil {
		return refuse(BadProfile, "%v", err)
	}
	upload, err := parseDocument(clean)
	if err != nil {
		return refuse(BadProfile, "%v", err)
	}
	for _, section := range sectionsRebuiltOnReset {
		delete(upload, section)
	}
	raw, err := upload.encode()
	if err != nil {
		return err
	}
	server := record.Server.KeptThroughReset()
	fresh, err := MergeUpload(c, profile.Record{PlayerID: record.PlayerID}, &server, json.RawMessage(raw), now)
	if err != nil {
		return err
	}
	record.Profile, record.Server = fresh, server
	return nil
}
