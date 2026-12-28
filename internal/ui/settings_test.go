package tgview

func init() {
	// Headless ui.NewTester does not start mygo.App.Run(); avoid blocking on mygo.onMain.
	queryTGURLScheme = func() bool { return false }
}
