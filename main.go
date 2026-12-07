package main

import (
	"fmt"
	"os"

	"github.com/samzong/prompts/internal/gui"
	"github.com/samzong/prompts/internal/store"
)

var version = "0.1.9"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Println(version)
		return
	}
	st, err := store.Open("")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer st.Close()
	if err := gui.Run(st, version); err != nil {
		_ = st.Close()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
