package fake

import (
	"context"
	"os"
	"path/filepath"
)

// Folder implements target.Folders: a small project in the temporary folder, or the one in ASKSHALOM_DEMO_FOLDER.
func (s *sessions) Folder(context.Context, string) (string, error) {
	if d := os.Getenv("ASKSHALOM_DEMO_FOLDER"); d != "" {
		return d, nil
	}
	dir := filepath.Join(os.TempDir(), "ask-shalom-demo")
	for name, text := range map[string]string{
		"README.md":       "# Storefront\n\nA small shop.\n",
		"src/main.ts":     "import { pay } from './payment'\n\npay(12)\n",
		"src/payment.ts":  "export const pay = (n: number) => console.log(`paid ${n}`)\n",
		"public/shop.css": "body { margin: 0 }\n",
	} {
		at := filepath.Join(dir, name)
		if _, err := os.Stat(at); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
			return "", err
		}
	}
	return dir, nil
}
