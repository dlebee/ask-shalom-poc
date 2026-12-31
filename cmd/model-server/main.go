// model-server adds a server with open models to the ones that OpenCode's sessions in Ask Shalom use, as the app's Add a target
// does. The key comes on its input, so that it is in no command line: model-server NAME ADDRESS < key. With -d it takes one away.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/target/local/openmodels"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("model-server NAME ADDRESS < key, or model-server -d ADDRESS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if args[0] == "-d" {
		at, err := openmodels.Address(args[1], true)
		if err != nil {
			return err
		}
		return openmodels.Here().Remove(ctx, at)
	}
	key, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
	if err != nil {
		return err
	}
	s, err := openmodels.Here().Add(ctx, args[0], args[1], strings.TrimSpace(string(key)))
	if err == nil {
		fmt.Printf("%s: %s\n", s.Name, strings.Join(s.Models, ", "))
	}
	return err
}
