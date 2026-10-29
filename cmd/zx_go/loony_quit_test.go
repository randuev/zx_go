package main
import (
    "os";"regexp";"fmt";"testing"
    "github.com/conorarmstrong/zx_go/pkg/roms"
)
func TestLoonyQuitRealKey(t *testing.T){
    if os.Getenv("LOONYQUIT")==""{t.Skip("set LOONYQUIT=1")}
    mapRaw,_:=os.ReadFile("/tmp/loony.sym");syms:=map[string]uint16{}
    re:=regexp.MustCompile(`(\w+): (?:EQU|DEF[SE]) 0x0000([0-9A-Fa-f]{4})`)
    for _,m:=range re.FindAllStringSubmatch(string(mapRaw),-1){var v uint64;fmt.Sscanf(m[2],"%x",&v);syms[m[1]]=uint16(v)}
    prev:=cliFlagsActive;nf:=cliFlags{};nf.noSound=true;nf.headless=true;cliFlagsActive=&nf
    defer func(){cliFlagsActive=prev}()
    emu,err:=newEmulator(roms.ModelPlus2);if err!=nil{t.Fatal(err)}
    emu.paused.Store(false)
    if err:=loadTapeFile(emu,"/root/nerve-workspace/demos/loony/loony.tap");err!=nil{t.Fatal(err)}
    installTapeTrap(emu)
    landed:=false
    for f:=0;f<900&&!landed;f++{
        if f==40{emu.kbd.PressMatrixKey(6,0x01,true)}
        runOneFrameHeadless(emu,roms.ModelPlus2)
        if emu.cpu.IM==2&&emu.cpu.I==0xBE{landed=true;emu.kbd.PressMatrixKey(6,0x01,false)}
    }
    if !landed{t.Fatal("no land")}
    // run some flips, then press SPACE (row 6 col bit) and HOLD
    for f:=0;f<80;f++{runOneFrameHeadless(emu,roms.ModelPlus2)}
    emu.kbd.PressMatrixKey(6,0x02,true)  // col bit1 row 6 -> single bit $02? any real key
    ejected:=-1
    for f:=0;f<800;f++{
        runOneFrameHeadless(emu,roms.ModelPlus2)
        if emu.cpu.IM!=2{ejected=f;break}
    }
    emu.kbd.PressMatrixKey(6,0x02,false)
    fmt.Printf("kflag=%d kcnt=%d ejectf=%d pc=$%04X IM=%d\n",emu.mem.Read(syms["kflag"]),emu.mem.Read(syms["kcnt"]),ejected,emu.cpu.PC,emu.cpu.IM)
    if ejected<0{t.Fatal("real held key did NOT eject in 800 frames")}
    fmt.Println("real-key quit OK: ejection at f=",ejected,"pc=$%04X",emu.cpu.PC)
}
