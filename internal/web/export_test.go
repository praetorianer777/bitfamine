package web

func AcceptsAction(kind string) bool {
	_, ok := actionFields[kind]
	return ok
}
