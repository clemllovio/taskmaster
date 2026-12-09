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
gofmt -l ./manager
go vet ./manager
go test -race -count=5 ./manager/
```