import { useState } from "react";
import { MonthCalendar } from "@/components/ActivityCalendar";
import { useMemoFilterContext } from "@/contexts/MemoFilterContext";
import { useDateFilterNavigation } from "@/hooks";
import { getCurrentMonth } from "@/lib/calendar-utils";
import type { StatisticsData } from "@/types/statistics";
import { MonthNavigator } from "./MonthNavigator";

interface Props {
  statisticsData: StatisticsData;
  onDateSelect?: () => void;
}

interface SidebarCalendarProps extends Pick<Props, "statisticsData"> {
  month: string;
  selectedDate?: string;
  onMonthChange: (month: string) => void;
  onDayClick: (date: string) => void;
}

export const SidebarCalendar = ({ statisticsData, month, selectedDate, onMonthChange, onDayClick }: SidebarCalendarProps) => (
  <div className="group flex w-full flex-col text-mu-text-secondary animate-fade-in">
    <MonthNavigator visibleMonth={month} onMonthChange={onMonthChange} />
    <div className="w-full animate-scale-in">
      <MonthCalendar
        month={month}
        data={statisticsData.activityStats}
        selectedDate={selectedDate}
        onClick={onDayClick}
        timeBasis={statisticsData.timeBasis}
      />
    </div>
  </div>
);

const StatisticsView = (props: Props) => {
  const { filters } = useMemoFilterContext();
  const navigateToDateFilter = useDateFilterNavigation();
  const [visibleMonthString, setVisibleMonthString] = useState(getCurrentMonth);
  const selectedDate = filters.find((filter) => filter.factor === "displayTime")?.value;

  return (
    <SidebarCalendar
      statisticsData={props.statisticsData}
      month={visibleMonthString}
      selectedDate={selectedDate}
      onMonthChange={setVisibleMonthString}
      onDayClick={(date) => {
        navigateToDateFilter(date);
        props.onDateSelect?.();
      }}
    />
  );
};

export default StatisticsView;
