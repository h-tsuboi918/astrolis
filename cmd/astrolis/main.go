package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/h-tsuboi918/astrolis/internal/api"
	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/store/postgres"
	"github.com/h-tsuboi918/astrolis/web"
	"gopkg.in/yaml.v3"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const help = `使用方法
  astrolis migrate                                      データベースを初期化
  astrolis import --workspace スラッグ --snapshot 名前 --file パス [--workspace-name 名前]
  astrolis export --workspace スラッグ --snapshot 名前 [--output パス]
  astrolis serve [--addr 127.0.0.1:8080]
`

func flags(command string, args []string, define func(*flag.FlagSet)) error {
	set := flag.NewFlagSet(command, flag.ContinueOnError)
	set.SetOutput(io.Discard)
	define(set)
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(os.Stderr, help)
			return err
		}
		return errors.New("オプションの指定が正しくありません。使用方法は --help で確認できます")
	}
	if set.NArg() != 0 {
		return errors.New("位置引数は指定できません")
	}
	return nil
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		_, err := fmt.Fprint(out, help)
		return err
	}
	command, args := args[0], args[1:]
	databaseURL := os.Getenv("DATABASE_URL")
	switch command {
	case "migrate":
		if err := flags(command, args, func(*flag.FlagSet) {}); err != nil {
			return err
		}
		if value := os.Getenv("MIGRATION_DATABASE_URL"); value != "" {
			databaseURL = value
		}
		store, err := postgres.Open(ctx, databaseURL)
		if err != nil {
			return err
		}
		defer store.Close()
		return store.Migrate(ctx)
	case "import", "export":
		return transfer(ctx, command, args, out, databaseURL)
	case "serve":
		var addr string
		defaultAddr := os.Getenv("ASTROLIS_LISTEN_ADDR")
		if defaultAddr == "" {
			defaultAddr = "127.0.0.1:8080"
		}
		if err := flags(command, args, func(set *flag.FlagSet) {
			set.StringVar(&addr, "addr", defaultAddr, "待受アドレス")
		}); err != nil {
			return err
		}
		return serve(ctx, addr, databaseURL)
	default:
		return errors.New("未対応のコマンドです。使用方法は --help で確認できます")
	}
}

func transfer(ctx context.Context, command string, args []string, out io.Writer, databaseURL string) error {
	var slug, workspaceName, snapshotName, path string
	if err := flags(command, args, func(set *flag.FlagSet) {
		set.StringVar(&slug, "workspace", "", "ワークスペースのスラッグ")
		set.StringVar(&snapshotName, "snapshot", "", "スナップショット名")
		if command == "import" {
			set.StringVar(&workspaceName, "workspace-name", "", "新規ワークスペース名")
			set.StringVar(&path, "file", "", "入力 YAML のパス")
		} else {
			set.StringVar(&path, "output", "", "出力 YAML のパス")
		}
	}); err != nil {
		return err
	}
	if slug == "" || snapshotName == "" {
		return errors.New("--workspace と --snapshot を指定してください")
	}
	if command == "import" {
		if path == "" {
			return errors.New("--file を指定してください")
		}
		return importSnapshot(ctx, databaseURL, slug, workspaceName, snapshotName, path)
	}
	return exportSnapshot(ctx, databaseURL, slug, snapshotName, path, out)
}

func importSnapshot(ctx context.Context, databaseURL, slug, workspaceName, snapshotName, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return errors.New("入力ファイルを開けません")
	}
	defer file.Close()
	doc, err := model.Decode(file)
	if err != nil {
		return err
	}
	store, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	workspace, err := store.WorkspaceBySlug(ctx, slug)
	if errors.Is(err, postgres.ErrNotFound) {
		if workspaceName == "" {
			workspaceName = slug
		}
		workspace, err = store.CreateWorkspace(ctx, slug, workspaceName)
		if errors.Is(err, postgres.ErrConflict) {
			workspace, err = store.WorkspaceBySlug(ctx, slug)
		}
	}
	if err != nil {
		return err
	}
	_, err = store.Import(ctx, workspace.ID, snapshotName, doc)
	return err
}

func exportSnapshot(ctx context.Context, databaseURL, slug, snapshotName, output string, out io.Writer) error {
	store, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	workspace, err := store.WorkspaceBySlug(ctx, slug)
	if err != nil {
		return err
	}
	snapshot, err := store.SnapshotByName(ctx, workspace.ID, snapshotName)
	if err != nil {
		return err
	}
	doc, err := store.Load(ctx, workspace.ID, snapshot.ID)
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return errors.New("構成を YAML に変換できません")
	}
	if output != "" {
		if err := os.WriteFile(output, data, 0600); err != nil {
			return errors.New("出力ファイルに書き込めません")
		}
		return nil
	}
	if _, err := out.Write(data); err != nil {
		return errors.New("標準出力に書き込めません")
	}
	return nil
}

func serve(ctx context.Context, address, databaseURL string) error {
	config := api.Config{
		Address: address, AuthMode: os.Getenv("ASTROLIS_AUTH_MODE"),
		AllowNoAuth: os.Getenv("ASTROLIS_DEV_ALLOW_NOAUTH") == "true",
		Static:      web.Handler(),
	}
	store, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	handler, err := api.New(store, config)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdown); err != nil {
				_ = server.Close()
			}
		case <-stopped:
		}
	}()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errors.New("HTTP サーバーを起動できません")
	}
	return nil
}
