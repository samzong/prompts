package assets

import "embed"

//go:embed index.html picker.html tokens.css app.css icons.js dom.js views.js app.js picker.js
var FS embed.FS
