package service

type Notifier interface {
	Notify(message string)
}

type mailer struct{}

func (m *mailer) Notify(message string) {}

func Dispatch(n Notifier) {
	n.Notify("hello")
}

func UseDispatch() {
	Dispatch(mailer{})
}
