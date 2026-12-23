// Comando acervo: o app desktop que fica na bandeja.
//
// Aberto de fora da pasta do app, ele se instala (ver internal/app); com o
// app já aberto, só abre a interface no navegador.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/iagonca/Acervo/internal/app"
)

// version é definida no build de release: -ldflags "-X main.version=0.1.0".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "mostra a versão e sai")
	autostart := flag.Bool("autostart", false, "aberto pelo Windows no login: fica só na bandeja")
	afterUpdate := flag.Bool("after-update", false, "aberto pela versão anterior depois de uma atualização")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}
	err := app.Run(app.Options{Version: version, Autostart: *autostart, AfterUpdate: *afterUpdate})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Acervo:", err)
		os.Exit(1)
	}
}
