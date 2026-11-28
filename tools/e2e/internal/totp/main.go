package main

import (
	"fmt"
	"github.com/pquerna/otp/totp"
	"os"
	"time"
)

func main() { c, _ := totp.GenerateCode(os.Args[1], time.Now()); fmt.Print(c) }
