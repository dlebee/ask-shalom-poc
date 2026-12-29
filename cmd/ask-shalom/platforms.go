package main

// Platforms register themselves by name (target.Register) when imported. The client knows them only
// by the platform name stored in each target ref.
import (
	_ "github.com/dlebee/ask-shalom-poc/target/fake"
	_ "github.com/dlebee/ask-shalom-poc/target/kevaso"
	_ "github.com/dlebee/ask-shalom-poc/target/kubernetes"
	_ "github.com/dlebee/ask-shalom-poc/target/local"
)
