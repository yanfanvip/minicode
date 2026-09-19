package main

import (
    "database/sql"
    "fmt"
    _ "modernc.org/sqlite"
)

func main() {
    db, err := sql.Open("sqlite", "/vol1/1000/workspaces/minicode/.minicode/config.db")
    if err != nil {
        fmt.Println("ERROR:", err)
        return
    }
    defer db.Close()

    rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
    if err != nil {
        fmt.Println("ERROR:", err)
        return
    }
    defer rows.Close()

    var tables []string
    for rows.Next() {
        var name string
        rows.Scan(&name)
        tables = append(tables, name)
    }

    for _, t := range tables {
        var count int
        db.QueryRow("SELECT COUNT(*) FROM " + t).Scan(&count)
        marker := ""
        if count > 0 {
            marker = " ← ACTIVE"
        }
        fmt.Printf("%-35s %d rows%s\n", t, count, marker)
    }
}
