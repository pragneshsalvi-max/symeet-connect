package main

import (
	"log"
	"os"

	"github.com/joho/godotenv"
	"symeet-connect/internal/app"
)

func main() {
	_ = godotenv.Load()
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	srv, err := app.New()
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("SyMeet Connect listening on :%s", port)
	if err := srv.Run(":" + port); err != nil {
		log.Fatal(err)
	}
}
