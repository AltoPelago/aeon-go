package core

import (
	"testing"
)

var benchmarkSimpleSource = `
name = "Aeon"
version = 1
enabled = true
tags = ["fast", "safe", "compact"]
config = {
    timeout = 30
    retries = 3
    endpoint = "https://api.example.com/v1"
}
`

var benchmarkComplexSource = `
aeon:header = {
    mode = "strict"
    meta = {
        document:string = "benchmark-suite"
        version:number = 1.0
    }
}

user:object = {
    id:number = 1001
    name:string = "Alice Cooper"
    active:boolean = true
    roles:list<string> = ["admin", "developer"]
    metadata:object = {
        created:date = 2025-01-15
        last_login:time = 09:30:00Z
    }
}

settings:object = {
    theme:string = "dark"
    notifications:boolean = false
    limits:object = {
        max_connections:number = 500
        rate_per_sec:number = 1000
    }
}
`

func BenchmarkTokenizeSimple(b *testing.B) {
	b.ReportAllocs()
	b.SetBytes(int64(len(benchmarkSimpleSource)))
	for i := 0; i < b.N; i++ {
		_ = Tokenize(benchmarkSimpleSource)
	}
}

func BenchmarkTokenizeComplex(b *testing.B) {
	b.ReportAllocs()
	b.SetBytes(int64(len(benchmarkComplexSource)))
	for i := 0; i < b.N; i++ {
		_ = Tokenize(benchmarkComplexSource)
	}
}

func BenchmarkCompileSimple(b *testing.B) {
	opts := CompileOptions{EffectiveMode: "transport"}
	b.ReportAllocs()
	b.SetBytes(int64(len(benchmarkSimpleSource)))
	for i := 0; i < b.N; i++ {
		_ = Compile(benchmarkSimpleSource, opts)
	}
}

func BenchmarkCompileComplex(b *testing.B) {
	opts := CompileOptions{EffectiveMode: "strict"}
	b.ReportAllocs()
	b.SetBytes(int64(len(benchmarkComplexSource)))
	for i := 0; i < b.N; i++ {
		_ = Compile(benchmarkComplexSource, opts)
	}
}
