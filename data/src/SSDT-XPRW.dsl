// Instant-wake fix. The DSDT's own GPRW and UPRW methods are renamed to XPRW
// by OpenCore, and these replacements answer "cannot wake" to macOS for the
// USB (0x6D) and older USB (0x0D) events. Other systems get the original.
DefinitionBlock ("", "SSDT", 2, "HKFIX", "METHOD", 0x00000001)
{
    External (XPRW, MethodObj)

    Method (METHOD, 2, NotSerialized)
    {
        If (_OSI ("Darwin"))
        {
            If (Arg0 == 0x6D)
            {
                Return (Package (0x02) { 0x6D, Zero })
            }

            If (Arg0 == 0x0D)
            {
                Return (Package (0x02) { 0x0D, Zero })
            }
        }

        Return (XPRW (Arg0, Arg1))
    }
}
