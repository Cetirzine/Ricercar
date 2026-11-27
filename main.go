// Ricercar — a scientific discovery harness: the Cogentic protocol (Cai et al., arXiv:2609.40324) run by a
// swarm of agents on Claude Code, Codex, Antigravity, Gemini CLI or any API, with SieveSci's
// oversight. A MyGo desktop app; `ricercar serve` runs it headless for a browser and
// `ricercar mcp` is the literature tool server the CLI agents use.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"ricercar/internal/agent"
	"ricercar/internal/app"
	"ricercar/internal/science"
	"ricercar/internal/swarm"
)

// Events carries every swarm event to the page: {kind, data}.
var Events = mygo.NewEvent[app.Event]("ricercar")

// secrets keeps API keys in the system credential store (Keychain, Credential Manager, libsecret),
// falling back to a 0600 file where there is none.
type secrets struct{ file *app.FileKeys }

func (s secrets) Get(id string) string {
	b, err := mygo.Secrets.Get("api-key:" + id)
	if err == nil {
		return string(b)
	}
	if errors.Is(err, errors.ErrUnsupported) {
		return s.file.Get(id)
	}
	return ""
}

func (s secrets) Set(id, v string) error {
	if v == "" {
		err := mygo.Secrets.Delete("api-key:" + id)
		if errors.Is(err, errors.ErrUnsupported) {
			return s.file.Set(id, "")
		}
		if errors.Is(err, mygo.ErrSecretNotFound) {
			return nil
		}
		return err
	}
	err := mygo.Secrets.Set("api-key:"+id, []byte(v))
	if errors.Is(err, errors.ErrUnsupported) {
		return s.file.Set(id, v)
	}
	return err
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp":
			// Started by a CLI agent: the same search engines, keys and proxy as the app.
			dataDir, err := mygo.App.Path(mygo.PathUserData)
			if err != nil {
				d, _ := os.UserConfigDir()
				dataDir = filepath.Join(d, "Ricercar")
			}
			app.Configure(app.LoadPreferences(dataDir), secrets{file: &app.FileKeys{Path: filepath.Join(dataDir, "keys.json")}})
			if err := science.ServeMCP(os.Stdin, os.Stdout); err != nil {
				log.Fatal(err)
			}
			return
		case "serve":
			serve(os.Args[2:])
			return
		case "version", "--version":
			fmt.Println("ricercar", app.Version)
			return
		}
	}
	agent.FixPATH()
	var win *mygo.Window
	dataDir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		d, _ := os.UserConfigDir()
		dataDir = filepath.Join(d, "Ricercar")
	}
	svc := app.New(app.Options{
		DataDir: dataDir,
		Keys:    secrets{file: &app.FileKeys{Path: filepath.Join(dataDir, "keys.json")}},
		Emit:    func(kind string, payload any) { Events.Broadcast(app.Event{Kind: kind, Data: payload}) },
		PickFolder: func() (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Choose the workspace", Directory: true, CreateDirectories: true, ButtonLabel: "Choose"})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
		Reveal: func(path string) error { mygo.Shell.ShowItemInFolder(path); return nil },
		KeepAwake: func(reason string) func() {
			a := mygo.Power.KeepAwake(reason, false)
			b := mygo.Power.KeepRunning(reason)
			return func() { a(); b() }
		},
	})
	mygo.BindAs("Ricercar", svc)

	mygo.App.WhenReady(func() {
		opts := mygo.WindowOptions{
			Title:           "Ricercar",
			Width:           1360,
			Height:          880,
			MinWidth:        880,
			MinHeight:       600,
			BackgroundColor: "light-dark(#f4efe4, #10140f)", // the page's paper in src/style.css
			StateKey:        "main",
			URL:             "/",
			TitleBarStyle:   mygo.TitleBarHiddenInset,
		}
		if runtime.GOOS == "darwin" {
			opts.TrafficLightPosition = &mygo.Point{X: 20, Y: 22}
		}
		win = mygo.NewWindow(opts)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:7788", "address to listen on (keep it on loopback unless you tunnel it)")
	web := fs.String("web", "", "folder of the built front end (default: dist next to the executable, else ./dist)")
	demo := fs.Bool("demo", false, "scripted agents and a separate demo workspace: see the interface without spending quota")
	_ = fs.Parse(args)
	agent.FixPATH()
	dir := *web
	if dir == "" {
		dir = "dist"
		if exe, err := os.Executable(); err == nil {
			if st, err := os.Stat(filepath.Join(filepath.Dir(exe), "dist")); err == nil && st.IsDir() {
				dir = filepath.Join(filepath.Dir(exe), "dist")
			}
		}
	}
	dataDir := ""
	if *demo {
		swarm.UseDemoAgents()
		dataDir = filepath.Join(os.TempDir(), "ricercar-demo")
	}
	srv, svc := app.NewServer(dir, dataDir)
	if *demo {
		st := svc.GetSettings()
		st.Workspace = filepath.Join(dataDir, "workspace")
		if _, err := svc.SaveSettings(st.Preferences); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Demo mode: scripted agents, workspace", st.Workspace)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Ricercar %s is serving %s\nOpen http://%s/?t=%s\n", app.Version, dir, ln.Addr(), srv.Token())
	log.Fatal(http.Serve(ln, srv))
}
