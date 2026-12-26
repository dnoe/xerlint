package xer

import (
	"errors"
	"time"
)

const (
	MaxScheduleBytes = 25 << 20 // 25 MiB hard cap
	MaxTables        = 256
	MaxRows          = 250_000
	MaxCols          = 256
	MaxDiagnostics   = 1000
)

var (
	ErrUnknownDialect   = errors.New("unknown or unsupported schedule format (offline xerlint supports Primavera P6 ERMHDR .xer and MS Project MSPDI .xml; PMXML <APIBusinessObjects> is supported via XerHook API)")
	ErrXMLDTDProhibited = errors.New("prohibited XML DOCTYPE or ENTITY declaration rejected at byte 0")
	ErrTooLarge         = errors.New("schedule payload exceeds maximum size or record limits")
)

type Dialect string

const (
	DialectXER   Dialect = "primavera_xer"
	DialectMSPDI Dialect = "mspdi_xml"
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

type Diagnostic struct {
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Line     int      `json:"line,omitempty"`
	Table    string   `json:"table,omitempty"`
	RecordID string   `json:"record_id,omitempty"`
	Field    string   `json:"field,omitempty"`
	Message  string   `json:"message"`
}

type ParseOptions struct {
	RepairMojibake bool
	StripPOBS      bool
	MaxBytes       int
	MaxRows        int
}

type CleanOptions struct {
	StripPOBS      bool
	StripRiskType  bool
	RepairMojibake bool
}

type CleanReport struct {
	POBSRowsRemoved      int  `json:"pobs_rows_removed"`
	POBSBytesRemoved     int  `json:"pobs_bytes_removed"`
	RiskTypeRowsRemoved  int  `json:"risk_type_rows_removed"`
	RiskTypeBytesRemoved int  `json:"risk_type_bytes_removed"`
	MojibakeRepaired     bool `json:"mojibake_repaired"`
	InputBytes           int  `json:"input_bytes"`
	OutputBytes          int  `json:"output_bytes"`
}

type Header struct {
	Version    string   `json:"version,omitempty"`
	ExportDate string   `json:"export_date,omitempty"`
	ExportFlag string   `json:"export_flag,omitempty"`
	UserID     string   `json:"user_id,omitempty"`
	DBName     string   `json:"db_name,omitempty"`
	ExportUser string   `json:"export_user,omitempty"`
	Currency   string   `json:"currency,omitempty"`
	RawFields  []string `json:"-"`
}

type POBSStats struct {
	Present  bool `json:"present"`
	RowCount int  `json:"row_count"`
	ByteSize int  `json:"byte_size"`
}

type Currency struct {
	CurrID        string `json:"curr_id"`
	ShortName     string `json:"short_name"`
	Symbol        string `json:"symbol"`
	DecimalDigits int    `json:"decimal_digits"`
	BaseExchE4    int64  `json:"base_exch_e4"`
}

type Project struct {
	ProjID         string     `json:"proj_id"`
	ShortName      string     `json:"short_name"`
	Name           string     `json:"name,omitempty"`
	PlanStartDate  string     `json:"plan_start_date,omitempty"`
	PlanEndDate    string     `json:"plan_end_date,omitempty"`
	LastRecalcDate string     `json:"last_recalc_date,omitempty"`
	ScdEndDate     string     `json:"scd_end_date,omitempty"`
	ExportFlag     string     `json:"export_flag,omitempty"`
	SumBaseProjID  string     `json:"sum_base_proj_id,omitempty"`
	OrigProjID     string     `json:"orig_proj_id,omitempty"`
	LastRecalcTime *time.Time `json:"-"`
	PlanStartTime  *time.Time `json:"-"`
	PlanEndTime    *time.Time `json:"-"`
	ScdEndTime     *time.Time `json:"-"`
}

type WBS struct {
	WBSID       string `json:"wbs_id"`
	ProjID      string `json:"proj_id"`
	ParentWBSID string `json:"parent_wbs_id,omitempty"`
	ShortName   string `json:"short_name"`
	Name        string `json:"name"`
	SeqNum      int64  `json:"seq_num"`
	ProjNode    bool   `json:"proj_node"`
	StatusCode  string `json:"status_code,omitempty"`
}

// ShiftInterval represents a working shift window [StartMin, EndMin) in minutes from midnight
// (0 <= StartMin < EndMin <= 2880; EndMin > 1440 represents overnight spillover into the next day).
type ShiftInterval struct {
	StartMin int64
	EndMin   int64
}

type Calendar struct {
	ClndrID             string                     `json:"clndr_id"`
	ProjID              string                     `json:"proj_id,omitempty"`
	Name                string                     `json:"name"`
	Type                string                     `json:"type,omitempty"`
	IsDefault           bool                       `json:"is_default"`
	DayHoursE4          int64                      `json:"day_hours_e4"`
	MinutesPerDay       int64                      `json:"minutes_per_day"`
	WeekMinutes         [7]int64                   `json:"week_minutes"` // 0=Sun..6=Sat
	Workdays            [7]bool                    `json:"workdays"`     // 0=Sun..6=Sat
	WeekShifts          [7][]ShiftInterval         `json:"-"`
	ExceptionHolidays   map[string]bool            `json:"-"` // YYYY-MM-DD -> non-working
	ExceptionWorkdays   map[string]bool            `json:"-"` // YYYY-MM-DD -> working override
	ExceptionWorkShifts map[string][]ShiftInterval `json:"-"`
	Holidays            []string                   `json:"holidays,omitempty"`
	RawData             string                     `json:"-"`
}

type Task struct {
	TaskID            string `json:"task_id"`
	ProjID            string `json:"proj_id"`
	WBSID             string `json:"wbs_id"`
	ClndrID           string `json:"clndr_id"`
	TaskCode          string `json:"task_code"`
	TaskName          string `json:"task_name"`
	TaskType          string `json:"task_type"`
	DurationType      string `json:"duration_type,omitempty"`
	StatusCode        string `json:"status_code"`
	PhysCompleteBps   int64  `json:"phys_complete_bps"`
	TargetDrtnHoursE4 int64  `json:"target_drtn_hours_e4"`
	RemainDrtnHoursE4 int64  `json:"remain_drtn_hours_e4"`
	TargetDrtnMin     int64  `json:"target_drtn_min"`
	RemainDrtnMin     int64  `json:"remain_drtn_min"`
	TotalFloatHoursE4 int64  `json:"total_float_hours_e4"`
	FreeFloatHoursE4  int64  `json:"free_float_hours_e4"`
	TotalFloatMin     int64  `json:"total_float_min"`
	FreeFloatMin      int64  `json:"free_float_min"`
	HasTotalFloat     bool   `json:"has_total_float"`
	TargetWorkHoursE4 int64  `json:"target_work_hours_e4"`
	ActWorkHoursE4    int64  `json:"act_work_hours_e4"`
	RemainWorkHoursE4 int64  `json:"remain_work_hours_e4"`
	PrimaryRsrcID     string `json:"primary_rsrc_id,omitempty"`
	ConstraintType    string `json:"cstr_type,omitempty"`
	ConstraintDate    string `json:"cstr_date,omitempty"`
	ConstraintType2   string `json:"cstr_type2,omitempty"`
	ConstraintDate2   string `json:"cstr_date2,omitempty"`
	EarlyStart        string `json:"early_start_date,omitempty"`
	EarlyEnd          string `json:"early_end_date,omitempty"`
	LateStart         string `json:"late_start_date,omitempty"`
	LateEnd           string `json:"late_end_date,omitempty"`
	ActualStart       string `json:"act_start_date,omitempty"`
	ActualEnd         string `json:"act_end_date,omitempty"`
	RestartDate       string `json:"restart_date,omitempty"`
	TargetStart       string `json:"target_start_date,omitempty"`
	TargetEnd         string `json:"target_end_date,omitempty"`
	DrivingPathFlag   bool   `json:"driving_path_flag"`
	FloatPath         int64  `json:"float_path,omitempty"`
	FloatPathOrder    int64  `json:"float_path_order,omitempty"`
	GUID              string `json:"guid,omitempty"`
	Line              int    `json:"-"`

	EarlyStartTime  *time.Time `json:"-"`
	EarlyEndTime    *time.Time `json:"-"`
	LateStartTime   *time.Time `json:"-"`
	LateEndTime     *time.Time `json:"-"`
	ActualStartTime *time.Time `json:"-"`
	ActualEndTime   *time.Time `json:"-"`
	RestartTime     *time.Time `json:"-"`
	TargetStartTime *time.Time `json:"-"`
	TargetEndTime   *time.Time `json:"-"`
}

type Predecessor struct {
	TaskPredID string `json:"task_pred_id"`
	TaskID     string `json:"task_id"`
	PredTaskID string `json:"pred_task_id"`
	ProjID     string `json:"proj_id"`
	PredProjID string `json:"pred_proj_id,omitempty"`
	PredType   string `json:"pred_type"` // PR_FS, PR_SS, PR_FF, PR_SF
	LagHoursE4 int64  `json:"lag_hours_e4"`
	LagMin     int64  `json:"lag_min"`
	Line       int    `json:"-"`
}

type Resource struct {
	RsrcID        string `json:"rsrc_id"`
	ParentRsrcID  string `json:"parent_rsrc_id,omitempty"`
	ClndrID       string `json:"clndr_id,omitempty"`
	Name          string `json:"name"`
	ShortName     string `json:"short_name"`
	Type          string `json:"type,omitempty"` // RT_Labor, RT_Mat, RT_Equip
	Email         string `json:"email,omitempty"`
	EmployeeCode  string `json:"employee_code,omitempty"`
	Phone         string `json:"phone_num,omitempty"`
	Notes         string `json:"rsrc_notes,omitempty"`
	DefQtyPerHrE4 int64  `json:"def_qty_per_hr_e4"`
}

type TaskResource struct {
	TaskRsrcID      string `json:"taskrsrc_id"`
	TaskID          string `json:"task_id"`
	ProjID          string `json:"proj_id"`
	RsrcID          string `json:"rsrc_id"`
	TargetQtyE4     int64  `json:"target_qty_e4"`
	RemainQtyE4     int64  `json:"remain_qty_e4"`
	ActRegQtyE4     int64  `json:"act_reg_qty_e4"`
	TargetCostMinor int64  `json:"target_cost_minor"`
	RemainCostMinor int64  `json:"remain_cost_minor"`
	ActRegCostMinor int64  `json:"act_reg_cost_minor"`
	CostPerQtyE4    int64  `json:"cost_per_qty_e4"`
}

type ActivityCodeType struct {
	TypeID string `json:"actv_code_type_id"`
	Name   string `json:"actv_code_type"`
	Scope  string `json:"scope,omitempty"`
}

type ActivityCode struct {
	CodeID   string `json:"actv_code_id"`
	ParentID string `json:"parent_actv_code_id,omitempty"`
	TypeID   string `json:"actv_code_type_id"`
	Name     string `json:"actv_code_name"`
	Short    string `json:"short_name"`
}

type TaskActivityCode struct {
	TaskID string `json:"task_id"`
	TypeID string `json:"actv_code_type_id"`
	CodeID string `json:"actv_code_id"`
	ProjID string `json:"proj_id"`
}

type UDFType struct {
	TypeID    string `json:"udf_type_id"`
	TableName string `json:"table_name"`
	Name      string `json:"udf_type_name"`
	Label     string `json:"udf_type_label"`
	DataType  string `json:"logical_data_type"`
}

type UDFValue struct {
	TypeID string `json:"udf_type_id"`
	FKID   string `json:"fk_id"`
	ProjID string `json:"proj_id"`
	Date   string `json:"udf_date,omitempty"`
	Number string `json:"udf_number,omitempty"`
	Text   string `json:"udf_text,omitempty"`
	CodeID string `json:"udf_code_id,omitempty"`
}

type TaskMemo struct {
	MemoID     string `json:"memo_id,omitempty"`
	TaskID     string `json:"task_id,omitempty"`
	MemoTypeID string `json:"memo_type_id,omitempty"`
	ProjID     string `json:"proj_id,omitempty"`
	Text       string `json:"task_memo,omitempty"`
}

type WBSMemo struct {
	MemoID     string `json:"wbs_memo_id,omitempty"`
	WBSID      string `json:"wbs_id,omitempty"`
	MemoTypeID string `json:"memo_type_id,omitempty"`
	ProjID     string `json:"proj_id,omitempty"`
	Text       string `json:"wbs_memo,omitempty"`
}

type Document struct {
	Dialect           Dialect            `json:"dialect"`
	RawBytes          int                `json:"raw_bytes"`
	HadBOM            bool               `json:"had_bom"`
	HadMojibake       bool               `json:"had_mojibake"`
	Repairs           []string           `json:"repairs,omitempty"`
	Header            Header             `json:"header"`
	Currencies        []Currency         `json:"currencies,omitempty"`
	Projects          []Project          `json:"projects,omitempty"`
	WBS               []WBS              `json:"wbs,omitempty"`
	Calendars         []Calendar         `json:"calendars,omitempty"`
	Tasks             []Task             `json:"tasks,omitempty"`
	TaskMemos         []TaskMemo         `json:"task_memos,omitempty"`
	WBSMemos          []WBSMemo          `json:"wbs_memos,omitempty"`
	Predecessors      []Predecessor      `json:"predecessors,omitempty"`
	Resources         []Resource         `json:"resources,omitempty"`
	TaskResources     []TaskResource     `json:"task_resources,omitempty"`
	ActivityCodeTypes []ActivityCodeType `json:"activity_code_types,omitempty"`
	ActivityCodes     []ActivityCode     `json:"activity_codes,omitempty"`
	TaskActivityCodes []TaskActivityCode `json:"task_activity_codes,omitempty"`
	UDFTypes          []UDFType          `json:"udf_types,omitempty"`
	UDFValues         []UDFValue         `json:"udf_values,omitempty"`
	POBS              POBSStats          `json:"pobs"`
	Diagnostics       []Diagnostic       `json:"diagnostics"`
	diagTruncated     bool
	errorCount        int
}

func (d *Document) appendDiagnostic(diag Diagnostic) {
	if diag.Severity == SeverityError {
		d.errorCount++
	}
	if len(d.Diagnostics) >= MaxDiagnostics {
		if d.diagTruncated && diag.Severity != SeverityError {
			return
		}
		if diag.Severity == SeverityError {
			for i := len(d.Diagnostics) - 1; i >= 0; i-- {
				if d.Diagnostics[i].Severity != SeverityError && d.Diagnostics[i].Code != "WARN_DIAGNOSTICS_TRUNCATED" {
					d.Diagnostics[i] = diag
					return
				}
			}
			for i := len(d.Diagnostics) - 1; i >= 0; i-- {
				if d.Diagnostics[i].Severity != SeverityError {
					d.Diagnostics[i] = diag
					return
				}
			}
			return
		}
		if !d.diagTruncated {
			d.diagTruncated = true
			for i := len(d.Diagnostics) - 1; i >= 0; i-- {
				if d.Diagnostics[i].Severity != SeverityError {
					d.Diagnostics[i] = Diagnostic{
						Severity: SeverityWarning,
						Code:     "WARN_DIAGNOSTICS_TRUNCATED",
						Message:  "diagnostics truncated after reaching maximum 1000 entries",
					}
					break
				}
			}
		}
		return
	}
	d.Diagnostics = append(d.Diagnostics, diag)
}

func (d *Document) HasErrors() bool {
	if d.errorCount > 0 {
		return true
	}
	for _, diag := range d.Diagnostics {
		if diag.Severity == SeverityError {
			return true
		}
	}
	return false
}

// PrimaryProjectIDs returns the set of primary (non-stub, non-baseline) project IDs in d.
func (d *Document) PrimaryProjectIDs() map[string]bool {
	if d == nil || len(d.Projects) == 0 {
		return nil
	}
	baselineIDs := make(map[string]bool, len(d.Projects))
	exportYIDs := make(map[string]bool, len(d.Projects))
	hasExportY := false
	for _, p := range d.Projects {
		if p.ExportFlag == "Y" || p.ExportFlag == "y" {
			hasExportY = true
			if p.ProjID != "" {
				exportYIDs[p.ProjID] = true
			}
		}
	}
	for _, p := range d.Projects {
		if p.SumBaseProjID != "" {
			baselineIDs[p.SumBaseProjID] = true
		}
		if p.OrigProjID != "" && (!exportYIDs[p.ProjID] || exportYIDs[p.OrigProjID]) {
			baselineIDs[p.ProjID] = true
		}
	}
	out := make(map[string]bool, len(d.Projects))
	for _, p := range d.Projects {
		if p.ProjID == "" || baselineIDs[p.ProjID] {
			continue
		}
		if hasExportY {
			if p.ExportFlag == "Y" || p.ExportFlag == "y" {
				out[p.ProjID] = true
			}
		} else if p.ExportFlag != "N" && p.ExportFlag != "n" {
			out[p.ProjID] = true
		}
	}
	if len(out) == 0 {
		for _, p := range d.Projects {
			if p.ProjID != "" && !baselineIDs[p.ProjID] {
				out[p.ProjID] = true
			}
		}
	}
	if len(out) == 0 {
		for _, p := range d.Projects {
			if p.ProjID != "" {
				out[p.ProjID] = true
			}
		}
	}
	return out
}

// IsPrimaryProject reports whether projID belongs to the primary (non-stub, non-baseline) project scope.
func (d *Document) IsPrimaryProject(projID string) bool {
	primary := d.PrimaryProjectIDs()
	if len(primary) == 0 || projID == "" {
		return true
	}
	return primary[projID]
}
