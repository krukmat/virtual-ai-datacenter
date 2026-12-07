package contracts

// RevisionState names the states defined by the distributed task contract.
type RevisionState string

const (
	Received   RevisionState = "RECIBIDA"
	Rejected   RevisionState = "RECHAZADA"
	Blocked    RevisionState = "BLOQUEADA"
	Ready      RevisionState = "LISTA"
	InProgress RevisionState = "EN_CURSO"
	Validating RevisionState = "VALIDANDO"
	Replan     RevisionState = "REPLANIFICAR"
	Accepted   RevisionState = "ACEPTADA"
	Exhausted  RevisionState = "AGOTADA"
	Canceled   RevisionState = "CANCELADA"
	Obsolete   RevisionState = "OBSOLETA"
)
