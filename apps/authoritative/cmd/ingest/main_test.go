package main

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{
		"SUPABASE_URL":        "https://abc.supabase.co",
		"SUPABASE_SECRET_KEY": "sb_secret_x",
		"INGEST_API_TOKEN":    "0123456789abcdef",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := config{
		Addr:        ":8095",
		GraphPath:   "internal/routing/data/campus_graph.npz",
		RESTURL:     "https://abc.supabase.co/rest/v1",
		SupabaseKey: "sb_secret_x",
		Token:       "0123456789abcdef",
	}
	if cfg != want {
		t.Fatalf("config = %+v, want %+v", cfg, want)
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{
		"INGEST_ADDR":         "127.0.0.1:9000",
		"CAMPUS_GRAPH_PATH":   "/app/campus_graph.npz",
		"SUPABASE_REST_URL":   "http://localhost:3000",
		"SUPABASE_SECRET_KEY": "jwt",
		"INGEST_API_TOKEN":    "0123456789abcdef",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:9000" || cfg.GraphPath != "/app/campus_graph.npz" || cfg.RESTURL != "http://localhost:3000" {
		t.Fatalf("config = %+v", cfg)
	}
}

func TestLoadConfigRequiresCredentialsAndAStrongToken(t *testing.T) {
	ok := map[string]string{
		"SUPABASE_URL":        "https://abc.supabase.co",
		"SUPABASE_SECRET_KEY": "sb_secret_x",
		"INGEST_API_TOKEN":    "0123456789abcdef",
	}
	cases := map[string]string{ // variable to break → part of the error
		"SUPABASE_URL":        "SUPABASE_URL",
		"SUPABASE_SECRET_KEY": "SUPABASE_SECRET_KEY",
		"INGEST_API_TOKEN":    "INGEST_API_TOKEN",
	}
	for key, want := range cases {
		m := map[string]string{}
		for k, v := range ok {
			m[k] = v
		}
		m[key] = ""
		if _, err := loadConfig(env(m)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("without %s: err = %v", key, err)
		}
	}
	m := map[string]string{}
	for k, v := range ok {
		m[k] = v
	}
	m["INGEST_API_TOKEN"] = "short"
	if _, err := loadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "16") {
		t.Errorf("short token: err = %v", err)
	}
}
