package mask

import (
	"encoding/json"
	"os"
)

// Profile records WHICH columns are masked and how. It holds no secrets
// and no data, only column names, modes and a password fingerprint.
type Profile struct {
	Check   string          `json:"check"`
	Columns map[string]Spec `json:"columns"`
}

func LoadProfile(path string) (*Profile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p := &Profile{}
	if err := json.Unmarshal(b, p); err != nil {
		return nil, err
	}
	if p.Columns == nil {
		p.Columns = map[string]Spec{}
	}
	return p, nil
}

func (p *Profile) Save(path string) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
