package main

// Platforms register themselves by name (target.Register) when imported. The client knows them only
// by the platform name stored in each target ref. Add kevaso and kubernetes here when they land:
//
//	_ "github.com/dlebee/ask-shalom-poc/target/kevaso"
//	_ "github.com/dlebee/ask-shalom-poc/target/kubernetes"
import (
	_ "github.com/dlebee/ask-shalom-poc/target/fake"
)
