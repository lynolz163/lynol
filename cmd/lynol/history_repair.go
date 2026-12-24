package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/lynolz163/lynol/config"
	"github.com/lynolz163/lynol/db"
	"github.com/lynolz163/lynol/internal/report"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// This entry point opens an existing database directly. In particular it must
// not run startup schema migrations, start the agents, or start notifications.
func historyRepair(parent context.Context, args []string, out, stderr io.Writer) int {
	const usage = "用法：lynol history-repair retests|mail|reports [参数]，子命令 -h 查看选项。默认只读。"
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		return 0
	}
	mode := args[0]
	fs := flag.NewFlagSet("history-repair "+mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	limit := fs.Duration("timeout", 2*time.Minute, "整个命令的运行时限")
	var apply bool
	var scope, kind, from, to, actor string
	var department int64
	switch mode {
	case "retests": // recovered fields are a read-only view
	case "mail", "reports":
		fs.BoolVar(&apply, "apply", false, "保存经证据确认的结果（默认预览）")
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if mode == "reports" {
		fs.StringVar(&kind, "kind", "", "weekly 或 monthly")
		fs.StringVar(&from, "from", "", "完整期间首日 YYYY-MM-DD，按上海时区")
		fs.StringVar(&to, "to", "", "完整期间末日 YYYY-MM-DD，含当日")
		fs.StringVar(&scope, "scope", "", "all 或 unassigned；指定部门请使用 -department")
		fs.Int64Var(&department, "department", -1, "要补报的部门 ID")
		fs.StringVar(&actor, "actor", "", "写入补报来源记录的经办人（保存时必填）")
	}
	if err := fs.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 || *limit <= 0 {
		fmt.Fprintln(stderr, "请使用命名参数，并设置正数运行时限")
		return 2
	}
	var filter db.FindingMetricsFilter
	if mode == "reports" {
		switch {
		case scope == "all" && department == -1:
		case scope == "unassigned" && department == -1:
			id := int64(0)
			filter.DepartmentID = &id
		case scope == "" && department > 0:
			filter.DepartmentID = &department
		default:
			fmt.Fprintln(stderr, "请选择 -scope all、-scope unassigned 或 -department 正整数")
			return 2
		}
		if (kind != "weekly" && kind != "monthly") || from == "" || to == "" || (apply && strings.TrimSpace(actor) == "") {
			fmt.Fprintln(stderr, "请填写 -kind weekly|monthly、-from 和 -to；保存时还需填写 -actor")
			return 2
		}
	}
	dsn, _, err := config.PostgresDSN()
	if err != nil {
		fmt.Fprintln(stderr, "请指定 LYNOL_PG_DSN 或有效的 lynol 数据库配置")
		return 2
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		fmt.Fprintln(stderr, "数据库连接配置格式有误")
		return 2
	}
	cfg.ConnectTimeout = 8 * time.Second
	cfg.RuntimeParams["application_name"] = "lynol_history_repair"
	cfg.RuntimeParams["lock_timeout"] = "3000"
	cfg.RuntimeParams["statement_timeout"] = "30000"
	if !apply {
		cfg.RuntimeParams["default_transaction_read_only"] = "on"
	}
	pool := stdlib.OpenDB(*cfg)
	defer pool.Close()
	ctx, cancel := context.WithTimeout(parent, *limit)
	defer cancel()
	if err = pool.PingContext(ctx); err != nil {
		fmt.Fprintln(stderr, "数据库连接失败，请检查目标地址、凭据和网络")
		return 1
	}
	database := &db.DB{DB: pool}
	var result any
	switch mode {
	case "retests":
		result, err = database.LegacyRetestInventory(ctx)
	case "mail":
		result, err = database.RepairLegacyOwnerMail(ctx, apply)
	case "reports":
		result, err = report.New(pool).RecoverHistoricalReports(ctx, kind, from, to, filter, strings.TrimSpace(actor), apply)
	}
	if result != nil {
		if outErr := json.NewEncoder(out).Encode(map[string]any{"operation": mode, "apply": apply, "result": result}); outErr != nil {
			fmt.Fprintf(stderr, "输出结果失败：%v\n", outErr)
			return 1
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "历史核对未完成：%v\n", err)
		return 1
	}
	return 0
}
