package main
import ("fmt"; "os"; "time"; "github.com/pquerna/otp/totp")
func main(){ c,_:=totp.GenerateCode(os.Args[1], time.Now()); fmt.Print(c) }
