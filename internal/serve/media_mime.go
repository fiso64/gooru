package serve

import "mime"

func init() {
	// mime.TypeByExtension may inherit host-specific /etc/mime.types entries.
	// Keep browser media/archive extensions deterministic across hosts.
	_ = mime.AddExtensionType(".webm", "video/webm")
	_ = mime.AddExtensionType(".weba", "audio/webm")
	_ = mime.AddExtensionType(".cbz", "application/vnd.comicbook+zip")
	for _, extension := range []string{".txt", ".text", ".log", ".nfo", ".ini", ".srt"} {
		_ = mime.AddExtensionType(extension, "text/plain; charset=utf-8")
	}
	for _, extension := range []string{".md", ".markdown"} {
		_ = mime.AddExtensionType(extension, "text/markdown; charset=utf-8")
	}
	for _, extension := range []string{".yaml", ".yml"} {
		_ = mime.AddExtensionType(extension, "application/yaml")
	}
	_ = mime.AddExtensionType(".toml", "application/toml")
	_ = mime.AddExtensionType(".csv", "text/csv; charset=utf-8")
	_ = mime.AddExtensionType(".tsv", "text/tab-separated-values; charset=utf-8")
	_ = mime.AddExtensionType(".vtt", "text/vtt; charset=utf-8")
}
