package repository

import "errors"

var ErrConflict = errors.New("repository conflict")
var ErrLeaseLost = errors.New("worker lease lost")
var ErrExpired = errors.New("record expired")
