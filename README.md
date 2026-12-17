# taskmaster

```
taskmaster
    ├── config/
    ├── logger/
    ├── shell/
    ├── manager/
    ├── go.mod
    ├── main.go
    └── README.md
```

```
go test -cover ./manager
gofmt -l ./manager
go vet ./manager
go test -race -count=5 ./manager/
```

https://pkg.go.dev/github.com/chzyer/readline