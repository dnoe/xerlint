package xer_test

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dnoe/xerlint/pkg/xer"
)

func TestNITCWWMSPDITimephasedDataDoesNotShadowParentFields(t *testing.T) {
	xmlInput := `<?xml version="1.0" encoding="UTF-8"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <Name>Timephased Test</Name>
  <StartDate>2026-01-05T08:00:00</StartDate>
  <StatusDate>2026-01-10T17:00:00</StatusDate>
  <Calendars>
    <Calendar>
      <UID>1</UID>
      <Name>Standard</Name>
      <IsBaseCalendar>1</IsBaseCalendar>
      <WeekDays>
        <WeekDay><DayType>2</DayType><DayWorking>1</DayWorking></WeekDay>
        <WeekDay><DayType>3</DayType><DayWorking>1</DayWorking></WeekDay>
        <WeekDay><DayType>4</DayType><DayWorking>1</DayWorking></WeekDay>
        <WeekDay><DayType>5</DayType><DayWorking>1</DayWorking></WeekDay>
        <WeekDay><DayType>6</DayType><DayWorking>1</DayWorking></WeekDay>
      </WeekDays>
    </Calendar>
  </Calendars>
  <Tasks>
    <Task>
      <UID>1</UID>
      <ID>1</ID>
      <Name>Design</Name>
      <Duration>PT40H0M0S</Duration>
      <Start>2026-01-05T08:00:00</Start>
      <Finish>2026-01-09T17:00:00</Finish>
      <Baseline>
        <Number>0</Number>
        <Start>2026-01-05T08:00:00</Start>
        <Finish>2026-01-09T17:00:00</Finish>
        <TimephasedData>
          <Type>1</Type>
          <UID>999</UID>
          <Start>2026-01-06T08:00:00</Start>
          <Finish>2026-01-06T17:00:00</Finish>
          <Value>PT8H0M0S</Value>
        </TimephasedData>
      </Baseline>
      <TimephasedData>
        <Type>4</Type>
        <UID>888</UID>
        <Start>2026-01-07T08:00:00</Start>
        <Finish>2026-01-07T17:00:00</Finish>
        <Value>PT8H0M0S</Value>
      </TimephasedData>
    </Task>
    <Task>
      <UID>2</UID>
      <ID>2</ID>
      <Name>Build</Name>
      <Duration>PT40H0M0S</Duration>
      <Start>2026-01-12T08:00:00</Start>
      <Finish>2026-01-16T17:00:00</Finish>
      <PredecessorLink>
        <PredecessorUID>1</PredecessorUID>
        <Type>1</Type>
        <LinkLag>0</LinkLag>
        <LagFormat>7</LagFormat>
      </PredecessorLink>
    </Task>
  </Tasks>
  <Resources>
    <Resource>
      <UID>10</UID>
      <Name>Lead Engineer</Name>
      <Type>1</Type>
      <TimephasedData>
        <Type>2</Type>
        <UID>777</UID>
        <Start>2026-01-05T08:00:00</Start>
        <Finish>2026-01-05T17:00:00</Finish>
        <Value>PT8H0M0S</Value>
      </TimephasedData>
    </Resource>
  </Resources>
  <Assignments>
    <Assignment>
      <UID>100</UID>
      <TaskUID>1</TaskUID>
      <ResourceUID>10</ResourceUID>
      <Work>PT40H0M0S</Work>
      <TimephasedData>
        <Type>1</Type>
        <UID>666</UID>
        <Start>2026-01-05T08:00:00</Start>
        <Finish>2026-01-05T17:00:00</Finish>
        <Value>PT8H0M0S</Value>
      </TimephasedData>
    </Assignment>
  </Assignments>
</Project>`

	doc, err := xer.Parse([]byte(xmlInput), xer.ParseOptions{})
	if err != nil {
		t.Fatalf("ParseMSPDI failed: %v", err)
	}
	if len(doc.Tasks) != 2 {
		t.Fatalf("got %d tasks, want 2", len(doc.Tasks))
	}
	if doc.Tasks[0].TaskID != "1" {
		t.Fatalf("task 1 UID shadowed: got %q, want %q", doc.Tasks[0].TaskID, "1")
	}
	if !strings.HasPrefix(doc.Tasks[0].TargetStart, "2026-01-05") && !strings.HasPrefix(doc.Tasks[0].EarlyStart, "2026-01-05") {
		t.Fatalf("task 1 start shadowed: target=%s early=%s", doc.Tasks[0].TargetStart, doc.Tasks[0].EarlyStart)
	}
	if len(doc.Predecessors) != 1 || doc.Predecessors[0].PredTaskID != "1" {
		t.Fatalf("unexpected preds: %+v", doc.Predecessors)
	}
	for _, d := range doc.Diagnostics {
		if d.Code == "ERR_ORPHAN_TASKPRED_FK" {
			t.Fatalf("unexpected false orphan pred error: %+v", d)
		}
	}
	if len(doc.Resources) != 1 || doc.Resources[0].RsrcID != "10" || doc.Resources[0].Type != "RT_Labor" {
		t.Fatalf("resource shadowed by TimephasedData: %+v", doc.Resources)
	}
	if len(doc.TaskResources) != 1 || doc.TaskResources[0].TaskID != "1" || doc.TaskResources[0].RsrcID != "10" {
		t.Fatalf("assignment shadowed by TimephasedData: %+v", doc.TaskResources)
	}
}

func TestNITCWWMultilineContinuationLinearAlloc(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("ERMHDR\t22.12\t2026-11-01\tProject\tuser\tFull Name\tDB\tUSD\n")
	b.WriteString("%T\tPROJECT\n%F\tproj_id\tproj_short_name\tlast_recalc_date\n%R\t1\tP1\t2026-11-01 08:00\n")
	b.WriteString("%T\tSCHEDOPTIONS\n%F\tschedoptions_id\tproj_id\tsched_notes\n%R\t1\t1\tstart")
	line := strings.Repeat("x", 20)
	for i := 0; i < 200000; i++ {
		b.WriteByte('\n')
		b.WriteString(line)
	}
	b.WriteString("\n%E\n")
	input := b.Bytes()

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	_, err := xer.Parse(input, xer.ParseOptions{})
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	alloc := after.TotalAlloc - before.TotalAlloc
	if elapsed > 2*time.Second {
		t.Fatalf("Parse multiline took too long: %v", elapsed)
	}
	if alloc > 60*1024*1024 {
		t.Fatalf("Parse multiline allocated too much: %d bytes", alloc)
	}
}
