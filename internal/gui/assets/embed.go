package assets

import "embed"

//go:embed index.html picker.html app.css dom.js app.js picker.js
var FS embed.FS
