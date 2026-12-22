package internal

import (
	"go/ast"
	"go/token"
	"strconv"
)

// generateGetters 生成getter
func generateGetters(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, field *ast.Field) {
	recv := ctx.recv()
	//经过检测，要么是基本类型的值类型，要么是struct的指针类型，且名字一定为1
	fieldName := field.Names[0].Name
	//getter
	file.Decls = append(file.Decls, &ast.FuncDecl{
		Name: ast.NewIdent(fieldNameToGetter(fieldName)),
		Type: &ast.FuncType{
			Params: &ast.FieldList{},
			Results: &ast.FieldList{
				List: []*ast.Field{
					{
						Type: field.Type,
					},
				},
			},
		},
		Recv: recvS(recv, structTypeExpr),
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.ReturnStmt{
					Results: []ast.Expr{
						&ast.SelectorExpr{
							X:   ast.NewIdent(recv),
							Sel: ast.NewIdent(fieldName),
						},
					},
				},
			},
		},
	})
}

// Both the setter and its child callback must pass the same bit mask.
func dirtyMask(idx int) ast.Expr {
	return &ast.BinaryExpr{
		X:  &ast.CallExpr{Fun: ast.NewIdent("uint64"), Args: []ast.Expr{&ast.BasicLit{Kind: token.INT, Value: "1"}}},
		Op: token.SHL,
		Y:  &ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(idx)},
	}
}

// generateSetters 生成setter
func generateSetters(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, field *ast.Field, idx int, exportSetter bool, needDirty bool) {
	recv := ctx.recv()
	//经过检测，要么是基本类型的值类型，要么是struct的指针类型，且名字一定为1
	fieldName := field.Names[0].Name
	isBaseType := isBasicType1(field.Type)
	//setter-body
	var setterBody []ast.Stmt
	target := &ast.SelectorExpr{X: ast.NewIdent(recv), Sel: ast.NewIdent(fieldName)}
	if needDirty && !isBaseType {
		setterBody = append(setterBody, &ast.ExprStmt{X: &ast.CallExpr{
			Fun:  selector(recv, "DirtyModel", "ReplaceChild"),
			Args: []ast.Expr{&ast.UnaryExpr{Op: token.AND, X: target}, ast.NewIdent("v"), dirtyMask(idx)},
		}})
	} else {
		setterBody = append(setterBody, &ast.AssignStmt{Lhs: []ast.Expr{target}, Tok: token.ASSIGN, Rhs: []ast.Expr{ast.NewIdent("v")}})
		if needDirty {
			setterBody = append(setterBody, &ast.ExprStmt{X: &ast.CallExpr{Fun: selector(recv, "DirtyModel", "UpdateDirty"), Args: []ast.Expr{dirtyMask(idx)}}})
		}
	}
	//setter方法体
	file.Decls = append(file.Decls, &ast.FuncDecl{
		Name: ast.NewIdent(fieldNameToSetter(fieldName, exportSetter)),
		Type: &ast.FuncType{
			Params: &ast.FieldList{
				List: []*ast.Field{
					{
						Names: []*ast.Ident{ast.NewIdent("v")},
						Type:  field.Type,
					},
				},
			},
		},
		Recv: recvS(recv, structTypeExpr),
		Body: &ast.BlockStmt{
			List: setterBody,
		},
	})
}

// genString 生成string方法
func genString(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field) {
	recv := ctx.recv()
	file.Decls = append(file.Decls, &ast.FuncDecl{
		Recv: recvS(recv, structTypeExpr),
		Name: ast.NewIdent("String"),
		Type: &ast.FuncType{
			Params: &ast.FieldList{
				List: []*ast.Field{},
			},
			Results: &ast.FieldList{
				List: []*ast.Field{
					{Type: ast.NewIdent("string")},
				},
			},
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.IfStmt{
					Cond: &ast.BinaryExpr{X: ast.NewIdent(recv), Op: token.EQL, Y: ast.NewIdent("nil")},
					Body: &ast.BlockStmt{
						List: []ast.Stmt{
							&ast.ReturnStmt{
								Results: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: `"<nil>"`}},
							},
						},
					},
				},
				&ast.AssignStmt{
					Lhs: []ast.Expr{&ast.Ident{Name: "doc"}},
					Tok: token.DEFINE,
					Rhs: []ast.Expr{
						buildUnnamedStructWithValue(recv, fields),
					},
				},
				&ast.ReturnStmt{
					Results: []ast.Expr{
						&ast.CallExpr{
							Fun:  selector("fmt", "Sprintf"),
							Args: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: "\"%v\""}, &ast.UnaryExpr{Op: token.AND, X: ast.NewIdent("doc")}},
						},
					},
				},
			},
		},
	})
}

// genJsonMarshal 生成json的marshal。使用值接收者使非指针值与指针均可按字段编码，nil 指针由 encoding/json 处理为 null。
func genJsonMarshal(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field) {
	recv := ctx.recv()
	file.Decls = append(file.Decls, &ast.FuncDecl{
		Recv: recvVal(recv, structTypeExpr),
		Name: ast.NewIdent("MarshalJSON"),
		Type: &ast.FuncType{
			Params: &ast.FieldList{
				List: []*ast.Field{},
			},
			Results: &ast.FieldList{
				List: []*ast.Field{
					{Type: &ast.ArrayType{Elt: ast.NewIdent("byte")}},
					{Type: ast.NewIdent("error")},
				},
			},
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.AssignStmt{
					Lhs: []ast.Expr{&ast.Ident{Name: "doc"}},
					Tok: token.DEFINE,
					Rhs: []ast.Expr{
						buildUnnamedStructWithValue(recv, fields),
					},
				},
				&ast.ReturnStmt{
					Results: []ast.Expr{
						&ast.CallExpr{
							Fun:  selector("json", "Marshal"),
							Args: []ast.Expr{ast.NewIdent("doc")},
						},
					},
				},
			},
		},
	})
}

// genJsonUnmarshal 生成json的Unmarshal
func genJsonUnmarshal(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident, fields []*ast.Field, exportSetter bool) {
	recv := ctx.recv()
	data := ctx.dataParam()
	var setList []ast.Stmt
	for _, field := range fields {
		name := field.Names[0].Name //已提前检查
		setList = append(setList, &ast.ExprStmt{
			X: &ast.CallExpr{
				Fun:  selector(recv, fieldNameToSetter(name, exportSetter)),
				Args: []ast.Expr{&ast.SelectorExpr{X: ast.NewIdent("doc"), Sel: ast.NewIdent(wireFieldName(fields, name))}},
			},
		})
	}

	f := &ast.FuncDecl{
		Recv: recvS(recv, structTypeExpr),
		Name: ast.NewIdent("UnmarshalJSON"),
		Type: &ast.FuncType{
			Params: &ast.FieldList{
				List: []*ast.Field{
					{
						Names: []*ast.Ident{ast.NewIdent(data)},
						Type:  &ast.ArrayType{Elt: ast.NewIdent("byte")},
					},
				},
			},
			Results: &ast.FieldList{
				List: []*ast.Field{
					{Type: ast.NewIdent("error")},
				},
			},
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.AssignStmt{
					Lhs: []ast.Expr{&ast.Ident{Name: "doc"}},
					Tok: token.DEFINE,
					Rhs: []ast.Expr{
						&ast.CompositeLit{
							Type: buildUnnamedStruct(fields),
						},
					},
				},
				&ast.IfStmt{
					Init: &ast.AssignStmt{
						Lhs: []ast.Expr{&ast.Ident{Name: "err"}},
						Tok: token.DEFINE,
						Rhs: []ast.Expr{&ast.CallExpr{
							Fun:  selector("json", "Unmarshal"),
							Args: []ast.Expr{ast.NewIdent(data), &ast.UnaryExpr{Op: token.AND, X: ast.NewIdent("doc")}},
						}},
					},
					Cond: notNil("err"),
					Body: &ast.BlockStmt{
						List: []ast.Stmt{
							&ast.ReturnStmt{
								Results: []ast.Expr{
									&ast.Ident{Name: "err"},
								},
							},
						},
					},
					Else: nil,
				},
			},
		},
	}
	//setter
	f.Body.List = append(f.Body.List, setList...)
	//return
	f.Body.List = append(f.Body.List, &ast.ReturnStmt{
		Results: []ast.Expr{
			ast.NewIdent("nil"),
		},
	})
	//all
	file.Decls = append(file.Decls, f)
}

// genClone 生成Clone方法,统一委托给gsmodel.Clone泛型helper
func genClone(ctx *genContext, file *ast.File, structTypeExpr *ast.Ident) {
	recv := ctx.recv()
	file.Decls = append(file.Decls, &ast.FuncDecl{
		Recv: recvS(recv, structTypeExpr),
		Name: ast.NewIdent("Clone"),
		Type: &ast.FuncType{
			Params: &ast.FieldList{
				List: []*ast.Field{},
			},
			Results: &ast.FieldList{
				List: []*ast.Field{
					{Type: &ast.StarExpr{X: structTypeExpr}},
					{Type: ast.NewIdent("error")},
				},
			},
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{
				&ast.ReturnStmt{
					Results: []ast.Expr{
						&ast.CallExpr{
							Fun:  selector("gsmodel", "Clone"),
							Args: []ast.Expr{ast.NewIdent(recv)},
						},
					},
				},
			},
		},
	})
}
