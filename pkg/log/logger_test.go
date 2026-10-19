package log

import (
	"os"
	"testing"
)

func TestNewLogger(t *testing.T) {
	type fields struct {
		level int32
		trace string
	}
	type args struct {
		v  []interface{}
		vf string
	}
	tests := []struct {
		name   string
		fields fields
		args   args
	}{
		{
			name: "Default Logger Debug",
			fields: fields{
				level: LevelAll,
				trace: "test",
			},
			args: args{
				v: []interface{}{
					"abc", 1, true,
				},

				vf: "output %s, %d, %v",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLogger(tt.fields.level, tt.fields.trace, os.Stderr)
			l.SetOutput(os.Stderr)
			l.SetLevel(LevelAll)
			l.Println(tt.args.v...)
			l.Debug(tt.args.v...)
			l.Info(tt.args.v...)
			l.Warn(tt.args.v...)
			l.Error(tt.args.v...)

			l.Debugf(tt.args.vf, tt.args.v...)
			l.Infof(tt.args.vf, tt.args.v...)
			l.Warnf(tt.args.vf, tt.args.v...)
			l.Errorf(tt.args.vf, tt.args.v...)
		})
	}
}

func TestNewStubLogger(t *testing.T) {
	type fields struct {
		level int32
		trace string
	}
	type args struct {
		v  []interface{}
		vf string
	}
	tests := []struct {
		name   string
		fields fields
		args   args
	}{
		{
			name: "Default Logger Debug",
			fields: fields{
				level: LevelAll,
				trace: "test",
			},
			args: args{
				v: []interface{}{
					"abc", 1, true,
				},

				vf: "output %s, %d, %v",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewStubLogger()
			l.SetOutput(os.Stderr)
			l.SetLevel(LevelAll)
			l.Println(tt.args.v...)
			l.Debug(tt.args.v...)
			l.Info(tt.args.v...)
			l.Warn(tt.args.v...)
			l.Error(tt.args.v...)

			l.Debugf(tt.args.vf, tt.args.v...)
			l.Infof(tt.args.vf, tt.args.v...)
			l.Warnf(tt.args.vf, tt.args.v...)
			l.Errorf(tt.args.vf, tt.args.v...)
		})
	}
}

func TestDefault(t *testing.T) {
	type fields struct {
		level int32
		trace string
	}
	type args struct {
		v  []interface{}
		vf string
	}
	tests := []struct {
		name   string
		fields fields
		args   args
	}{
		{
			name: "Default Logger Debug",
			fields: fields{
				level: LevelAll,
				trace: "test",
			},
			args: args{
				v: []interface{}{
					"abc", 1, true,
				},

				vf: "output %s, %d, %v",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			SetOutput(os.Stderr)
			SetLevel(LevelAll)
			Println(tt.args.v...)
			Debug(tt.args.v...)
			Info(tt.args.v...)
			Warn(tt.args.v...)
			Error(tt.args.v...)

			Debugf(tt.args.vf, tt.args.v...)
			Infof(tt.args.vf, tt.args.v...)
			Warnf(tt.args.vf, tt.args.v...)
			Errorf(tt.args.vf, tt.args.v...)
		})
	}
}
